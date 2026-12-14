package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

// implementationReportAcceptedAnswerV8 is the once-normalized admitted value
// stored inside the single interaction_answered answer blob. It binds the
// original external response bytes to its presented Brief/presentation and
// carries the validated report payload so completion never re-admits that
// work; the raw response keeps the submitted wire exactly, including empty
// arrays that typed remarshal would drop.
type implementationReportAcceptedAnswerV8 struct {
	CueSchema              string                                    `json:"cue_schema"`
	InteractionRef         string                                    `json:"interaction_ref"`
	Response               json.RawMessage                           `json:"response"`
	ImplementationBriefRef store.ContentRef                          `json:"implementation_brief_ref"`
	PresentationRef        store.ContentRef                          `json:"presentation_ref"`
	AdmittedReport         *deliberate.ImplementationReportPayloadV2 `json:"admitted_report,omitempty"`
}

func validateImplementationReportResponseV2(answer deliberate.ImplementationReportResponseV2Wire, ref store.ContentRef, brief implementationBriefReportFactsV8) (deliberate.ImplementationReportPayloadV2, error) {
	if answer.ResponseSchema != deliberate.ImplementationReportResponseV2 || answer.ImplementationBriefRef != ref {
		return deliberate.ImplementationReportPayloadV2{}, errors.New("report answer differs from selected immutable brief")
	}
	if answer.Action == "stop" {
		if answer.Report != nil || answer.TerminalDisposition != "" || answer.Rationale != "" || answer.AcceptedRiskRefs != nil {
			return deliberate.ImplementationReportPayloadV2{}, errors.New("report Stop carries report/disposition")
		}
		return deliberate.ImplementationReportPayloadV2{}, nil
	}
	if answer.Action != "report" || answer.Report == nil || !slices.Contains([]string{"completed", "completed_with_risk", "deferred", "unresolved", "failed"}, answer.TerminalDisposition) || strings.TrimSpace(answer.Rationale) == "" || answer.AcceptedRiskRefs == nil {
		return deliberate.ImplementationReportPayloadV2{}, fmt.Errorf("complete report lacks explicit operator terminal disposition: action=%q report=%t disposition=%q rationale=%q risks_nil=%t", answer.Action, answer.Report != nil, answer.TerminalDisposition, answer.Rationale, answer.AcceptedRiskRefs == nil)
	}
	payload, e := deliberate.ValidateImplementationReportV2(*answer.Report, brief.Obligations, brief.Risks)
	if e != nil {
		return deliberate.ImplementationReportPayloadV2{}, e
	}
	if (answer.TerminalDisposition == "completed_with_risk") != (len(answer.AcceptedRiskRefs) > 0) {
		return deliberate.ImplementationReportPayloadV2{}, errors.New("report terminal accepted risks differ from explicit disposition")
	}
	accepted := map[string]bool{}
	for _, risk := range payload.OriginalRisks {
		if risk.Exposure == "accepted" {
			accepted[risk.RiskRef] = true
		}
	}
	for _, risk := range payload.NewRisks {
		if risk.Exposure == "accepted" {
			accepted[risk.NewRiskRef] = true
		}
	}
	seen := map[string]bool{}
	for _, risk := range answer.AcceptedRiskRefs {
		if !accepted[risk] || seen[risk] {
			return deliberate.ImplementationReportPayloadV2{}, errors.New("report terminal cites unaccepted, foreign or repeated risk")
		}
		seen[risk] = true
	}
	if len(seen) != len(accepted) {
		return deliberate.ImplementationReportPayloadV2{}, errors.New("terminal disposition omits an accepted report risk")
	}
	if len(accepted) > 0 && answer.TerminalDisposition != "completed_with_risk" {
		return deliberate.ImplementationReportPayloadV2{}, errors.New("accepted report risk requires explicit completed-with-risk terminal disposition")
	}
	return payload, nil
}

// Cited evidence must be a real, digest-verified run-local blob of the exact
// advertised length. An unavailable artifact belongs in the explicit gap.
func validateImplementationReportEvidenceV2(reader *store.Store, report deliberate.ImplementationReportPayloadV2) error {
	check := func(items []deliberate.ReportEvidenceRefV2) error {
		for _, item := range items {
			_, actual, e := reader.ResolveBlobBounded(item.Content.BlobRef, item.Content.ByteLength)
			if e != nil || actual != item.Content {
				return errors.New("report cites unavailable or mismatched run-local evidence")
			}
		}
		return nil
	}
	for _, row := range report.Obligations {
		if e := check(row.Evidence.EvidenceRefs); e != nil {
			return e
		}
	}
	for _, row := range report.OriginalRisks {
		if e := check(row.Evidence.EvidenceRefs); e != nil {
			return e
		}
		if e := check(row.AcceptanceDecisionEvidence); e != nil {
			return e
		}
	}
	for _, row := range report.NewRisks {
		if e := check(row.Evidence.EvidenceRefs); e != nil {
			return e
		}
		if e := check(row.AcceptanceDecisionEvidence); e != nil {
			return e
		}
	}
	return nil
}

// prepareOperatorAnswer normalizes the external report once against its
// presented schema and Brief. It returns private accepted bytes to the common
// publisher. Completion consumes that value and never re-admits the work.
func (implementationReportRecordedBindingV8) prepareOperatorAnswer(reader *store.Store, state State, log ReducedRunLog, header cueHeader, original []byte) (preparedOperatorAnswer, error) {
	if len(original) > maxOperatorResponseBytes {
		return preparedOperatorAnswer{}, errors.New("report answer exceeds accepted input limit")
	}
	prior := log.Interactions[header.InteractionRef]
	if !prior.Open || prior.Answer != nil || prior.Presented == nil || state.PendingInteraction == nil || *prior.Presented != state.PendingInteraction.Brief || prior.Presentation != "implementation_report" || prior.Revision != int64(state.Run.Revision) {
		return preparedOperatorAnswer{}, errors.New("report cue differs from immutable presentation")
	}
	// The presented Brief is an already admitted object: it is read for its
	// bound facts, not reproved against a rebuilt identity.
	presented, err := readJSON[implementationReportBriefWireV2](reader, *prior.Presented)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	shape, err := readOperatorResponseSchema(reader, presented.ResponseSchema)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	var mapping map[string]any
	if err = header.Response.Decode(&mapping); err != nil || mapping == nil {
		return preparedOperatorAnswer{}, errors.New("invalid report response mapping")
	}
	raw, err := json.Marshal(mapping)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	if _, err = responsecontract.Validate(shape, raw); err != nil {
		return preparedOperatorAnswer{}, fmt.Errorf("invalid report response: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var answer deliberate.ImplementationReportResponseV2Wire
	if err = dec.Decode(&answer); err != nil || !slices.Contains(presented.Actions, answer.Action) {
		return preparedOperatorAnswer{}, errors.Join(errors.New("report action differs from advertised brief"), err)
	}
	// Stop uses only its captured presentation binding. A new report answer
	// needs the attached brief's accounting facts and cannot consume v3.
	var selected implementationBriefReportFactsV8
	if answer.Action == "report" {
		selected, err = readImplementationBriefReportFactsV8(reader, presented.ImplementationBriefRef)
		if err != nil {
			return preparedOperatorAnswer{}, err
		}
	}
	valid, e := validateImplementationReportResponseV2(answer, presented.ImplementationBriefRef, selected)
	if e != nil {
		return preparedOperatorAnswer{}, e
	}
	if answer.Action == "report" {
		if e = validateImplementationReportEvidenceV2(reader, valid); e != nil {
			return preparedOperatorAnswer{}, e
		}
	}
	accepted := implementationReportAcceptedAnswerV8{CueSchema: header.CueSchema, InteractionRef: header.InteractionRef, Response: json.RawMessage(raw), ImplementationBriefRef: presented.ImplementationBriefRef, PresentationRef: *prior.Presented}
	if answer.Action == "report" {
		accepted.AdmittedReport = &valid
	}
	// The normalized admitted value is stored once, before the single
	// interaction_answered entry carries its blob ref.
	canonical, err := json.Marshal(accepted)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	return preparedOperatorAnswer{Canonical: canonical, Action: answer.Action, RootInput: false}, nil
}
