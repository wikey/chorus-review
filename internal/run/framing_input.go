package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	"io"
)

const forwardInteractionBriefV1 = "chorus-review.forward-interaction-brief.v1"
const framingInputResponseV2 = "chorus-review.framing-input-response.v2"

var framingInputFamilyV8 = forwardFamily{Presentation: "framing_input", Stage: "framing", Step: "framing_input", ResultType: "chorus-review.interaction-outcome.v2", Successor: "framing_ballots", Actions: []string{"use_presented", "submit_alternate", "stop"}}

type interactionOutcomeV2 struct {
	Schema         string           `json:"schema"`
	InteractionRef string           `json:"interaction_ref"`
	AnswerRef      store.ContentRef `json:"answer_ref"`
	Action         string           `json:"action"`
	ResultRefs     []ArtifactRef    `json:"result_refs"`
	Result         string           `json:"result"`
}

type framingInputBriefFactsV1 struct {
	ReviewRecordRef   store.ContentRef `json:"review_record_ref"`
	ReviewContextRef  store.ContentRef `json:"review_context_ref"`
	PresentedInputRef store.ContentRef `json:"presented_input_ref"`
	ReviewBundleRef   store.ContentRef `json:"review_bundle_ref"`
	FindingRefs       []string         `json:"finding_refs"`
	Eligible          bool             `json:"eligible"`
}

type framingInputBriefV1 struct {
	Schema         string                   `json:"schema"`
	InteractionRef string                   `json:"interaction_ref"`
	StageRef       string                   `json:"stage_ref"`
	StepRef        string                   `json:"step_ref"`
	Family         string                   `json:"family"`
	Actions        []string                 `json:"actions"`
	DisplayPrompt  store.ContentRef         `json:"display_prompt"`
	ResponseSchema store.ContentRef         `json:"response_schema"`
	Facts          framingInputBriefFactsV1 `json:"facts"`
	Evidence       []ArtifactRef            `json:"evidence"`
}

func capturedForwardSchema(reader *store.Store, resolution ConfigurationResolutionV8, kind string) (store.ContentRef, []byte, error) {
	for _, binding := range resolution.DeliberationBinding {
		if binding.ArtifactType != "chorus-review."+kind+".schema" {
			continue
		}
		shape, err := reader.ReadBlob(binding.Content)
		return binding.Content, shape, err
	}
	return store.ContentRef{}, nil, fmt.Errorf("captured %s schema is missing", kind)
}

func approvedFramingContextV8(reader *store.Store, state State, resolution ConfigurationResolutionV8, step StepState, log ReducedRunLog) (deliberate.ReviewContext, deliberate.FramingInputV2, error) {
	var recordRef, candidateRef store.ContentRef
	completion := false
	for _, input := range step.Inputs {
		switch input.ArtifactType {
		case "chorus-review.review-record.v2":
			recordRef = input.Content
		case ReviewCompletionArtifactV1:
			recordRef, completion = input.Content, true
		case ReviewCandidateArtifactV1:
			candidateRef = input.Content
		}
	}
	if recordRef.BlobRef == "" || candidateRef.BlobRef == "" {
		return deliberate.ReviewContext{}, deliberate.FramingInputV2{}, errors.New("Framing input lacks approved Review roots")
	}
	var selected map[string]store.ContentRef
	var candidate reviewCandidateWire
	if completion {
		record, _, err := readCurrentCompletedReviewV8(reader, state, recordRef)
		if err != nil {
			return deliberate.ReviewContext{}, deliberate.FramingInputV2{}, err
		}
		if candidate, err = readJSON[reviewCandidateWire](reader, record.FinalCandidateRef); err != nil {
			return deliberate.ReviewContext{}, deliberate.FramingInputV2{}, err
		}
		if record.FinalCandidateRef != candidateRef || candidate.ConfigurationResolutionRef != state.Configuration.Resolution.Content || candidate.NormalizedPreviewRef == nil {
			return deliberate.ReviewContext{}, deliberate.FramingInputV2{}, errors.New("Framing input Review authority differs from its completed Review")
		}
		roster, err := completionFrozenRosterV8(state, record, candidate)
		if err != nil {
			return deliberate.ReviewContext{}, deliberate.FramingInputV2{}, err
		}
		selected = map[string]store.ContentRef{}
		for _, member := range roster {
			selected[member.RoleID] = member.SelectedValueRef
		}
	} else {
		record, approved, err := readCurrentApprovedReviewV8(reader, log, recordRef)
		if err != nil {
			return deliberate.ReviewContext{}, deliberate.FramingInputV2{}, err
		}
		candidate = approved
		if record.Outcome != "approved" || !record.RosterFrozen || record.FinalCandidateRef != candidateRef || record.ConfigurationResolutionRef != state.Configuration.Resolution.Content || candidate.NormalizedPreviewRef == nil || candidate.ConfigurationResolutionRef != record.ConfigurationResolutionRef || !candidate.Composition.ApprovalReady {
			return deliberate.ReviewContext{}, deliberate.FramingInputV2{}, errors.New("Framing input Review authority differs from admitted approval")
		}
		selected = map[string]store.ContentRef{}
		for _, role := range record.FrozenRoster {
			selected[role.RoleID] = role.SelectedValueRef
		}
	}
	raw, err := reader.ReadBlob(*candidate.NormalizedPreviewRef)
	if err != nil {
		return deliberate.ReviewContext{}, deliberate.FramingInputV2{}, err
	}
	var normalized normalize.Result
	decode := json.NewDecoder(bytes.NewReader(raw))
	decode.UseNumber()
	decode.DisallowUnknownFields()
	if err = decode.Decode(&normalized); err != nil {
		return deliberate.ReviewContext{}, deliberate.FramingInputV2{}, err
	}
	if err = decode.Decode(new(any)); !errors.Is(err, io.EOF) || normalized.NormalizedSchema != "chorus-review.normalized-findings.v1" || normalized.Findings == nil {
		return deliberate.ReviewContext{}, deliberate.FramingInputV2{}, errors.New("approved Review has invalid normalized findings")
	}
	context := deliberate.ReviewContext{Schema: deliberate.ReviewContextSchema, ReviewRecordRef: recordRef, NormalizedFindingsRef: *candidate.NormalizedPreviewRef, Roles: []deliberate.ReviewRoleOutcome{}, SourceRefs: []store.ContentRef{}, FailedSlots: normalized.FailedSlots, Diagnostics: normalized.Diagnostics, DiagnosticsRefs: []store.ContentRef{}}
	if context.FailedSlots == nil {
		context.FailedSlots = []string{}
	}
	if context.Diagnostics == nil {
		context.Diagnostics = []string{}
	}
	for _, role := range resolution.ResolvedRoles {
		outcome := deliberate.ReviewRoleOutcome{RoleID: role.RoleID, Status: "omitted", EvidenceRefs: []store.ContentRef{}, FailureRefs: []store.ContentRef{}, DiagnosticsRefs: []store.ContentRef{}}
		if ref, ok := selected[role.RoleID]; ok {
			outcome.Status, outcome.SelectedResultRef = "selected", &ref
			outcome.EvidenceRefs = append(outcome.EvidenceRefs, ref)
		}
		context.Roles = append(context.Roles, outcome)
	}
	bindings := []deliberate.FramingSourceBinding{}
	for _, source := range state.SourcePackage.SourceRecords {
		if source.Materialization.Content != nil {
			context.SourceRefs = append(context.SourceRefs, *source.Materialization.Content)
			bindings = append(bindings, deliberate.FramingSourceBinding{SourceRef: source.SourceRef, ContentRef: *source.Materialization.Content})
		}
	}
	findings, err := deliberate.ProjectReviewFindings(normalized.Findings, context.Roles, bindings)
	if err != nil {
		return deliberate.ReviewContext{}, deliberate.FramingInputV2{}, err
	}
	input := deliberate.FramingInputV2{Schema: deliberate.FramingInputSchemaV2, ReviewBundleRef: resolution.ReviewBundleRef, Findings: findings}
	return context, input, nil
}

type framingInputResponseWireV2 struct {
	ResponseSchema    string                               `json:"response_schema"`
	Action            string                               `json:"action"`
	PresentedInputRef *store.ContentRef                    `json:"presented_input_ref,omitempty"`
	AlternateInput    *deliberate.FramingAlternateEnvelope `json:"alternate_input,omitempty"`
}

func (framingInputRecordedBindingV8) prepareOperatorAnswer(reader *store.Store, state State, log ReducedRunLog, header cueHeader, original []byte) (preparedOperatorAnswer, error) {
	if len(original) > maxOperatorResponseBytes {
		return preparedOperatorAnswer{}, errors.New("Framing input cue exceeds accepted answer limit")
	}
	prior := log.Interactions[header.InteractionRef]
	if !prior.Open || prior.Answer != nil || prior.Presented == nil || *prior.Presented != state.PendingInteraction.Brief || prior.Presentation != "framing_input" || prior.Revision != int64(state.Run.Revision) {
		return preparedOperatorAnswer{}, errors.New("Framing input cue differs from current recorded presentation")
	}
	brief, err := readJSON[framingInputBriefV1](reader, *prior.Presented)
	if err != nil || brief.Schema != forwardInteractionBriefV1 || brief.Family != "framing_input" || brief.StageRef != "framing" || brief.StepRef != "framing_input" || brief.InteractionRef != header.InteractionRef {
		return preparedOperatorAnswer{}, errors.Join(errors.New("Framing input brief is not the recorded family"), err)
	}
	resolutionBytes, err := reader.ReadBlob(state.Configuration.Resolution.Content)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	resolution, err := DecodeConfigurationResolutionV8(resolutionBytes)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	var responseRef store.ContentRef
	for _, binding := range resolution.DeliberationBinding {
		if binding.ArtifactType == "chorus-review.framing-input-response-v2.schema" {
			responseRef = binding.Content
			break
		}
	}
	if responseRef.BlobRef == "" || responseRef != brief.ResponseSchema {
		return preparedOperatorAnswer{}, errors.New("Framing input response schema differs from capture")
	}
	responseShape, err := readOperatorResponseSchema(reader, responseRef)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	var responseObject map[string]any
	if err := header.Response.Decode(&responseObject); err != nil || responseObject == nil {
		return preparedOperatorAnswer{}, errors.New("invalid Framing input response mapping")
	}
	canonicalResponse, err := json.Marshal(responseObject)
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	if _, err = responsecontract.Validate(responseShape, canonicalResponse); err != nil {
		return preparedOperatorAnswer{}, fmt.Errorf("invalid current Framing input response: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(canonicalResponse))
	decoder.DisallowUnknownFields()
	var response framingInputResponseWireV2
	if err = decoder.Decode(&response); err != nil {
		return preparedOperatorAnswer{}, err
	}
	advertised := false
	for _, action := range brief.Actions {
		advertised = advertised || action == response.Action
	}
	if !advertised || response.ResponseSchema != framingInputResponseV2 || response.Action != "stop" && (response.PresentedInputRef == nil || *response.PresentedInputRef != brief.Facts.PresentedInputRef) {
		return preparedOperatorAnswer{}, errors.New("Framing input action or presented ref is not advertised")
	}
	// Validate the whole external input and every attachment before storing the
	// canonical accepted cue. Invalid responses leave no blob or log fact.
	var alternateBytes []byte
	attachmentBytes := [][]byte{}
	if response.Action == "submit_alternate" {
		if response.AlternateInput == nil || response.AlternateInput.MediaType != "application/json" {
			return preparedOperatorAnswer{}, errors.New("Framing alternate needs a JSON envelope")
		}
		alternateBytes, err = deliberate.DecodeFramingEnvelope(response.AlternateInput.FramingByteEnvelope)
		if err != nil {
			return preparedOperatorAnswer{}, err
		}
		selected, e := deliberate.DecodeFramingInputV2(alternateBytes, true)
		if e != nil || selected.ReviewContextRef != brief.Facts.ReviewContextRef || selected.ReviewBundleRef != brief.Facts.ReviewBundleRef {
			return preparedOperatorAnswer{}, errors.New("Framing alternate differs from captured Review context or Bundle")
		}
		context, e := readJSON[deliberate.ReviewContext](reader, brief.Facts.ReviewContextRef)
		if e != nil {
			return preparedOperatorAnswer{}, e
		}
		allowedEvidence, allowedSources := map[store.ContentRef]bool{}, map[store.ContentRef]bool{}
		for _, role := range context.Roles {
			if role.SelectedResultRef != nil {
				allowedEvidence[*role.SelectedResultRef] = true
			}
		}
		for _, source := range context.SourceRefs {
			allowedSources[source] = true
		}
		seen := map[store.ContentRef]bool{}
		for _, attachment := range response.AlternateInput.Attachments {
			data, e := deliberate.DecodeFramingEnvelope(attachment)
			if e != nil {
				return preparedOperatorAnswer{}, e
			}
			ref := store.ContentRef{BlobRef: attachment.SHA256, ByteLength: attachment.ByteLength}
			if seen[ref] || ref.BlobRef == response.AlternateInput.SHA256 {
				return preparedOperatorAnswer{}, errors.New("duplicate Framing alternate attachment")
			}
			seen[ref] = true
			allowedEvidence[ref], allowedSources[ref] = true, true
			attachmentBytes = append(attachmentBytes, data)
		}
		for _, finding := range selected.Findings {
			for _, ref := range finding.EvidenceRefs {
				if !allowedEvidence[ref] {
					return preparedOperatorAnswer{}, errors.New("Framing alternate evidence is outside captured Review/attachments")
				}
			}
			for _, ref := range finding.SourceRefs {
				if !allowedSources[ref] {
					return preparedOperatorAnswer{}, errors.New("Framing alternate source is outside captured Review/attachments")
				}
			}
		}
	}
	accepted, err := json.Marshal(struct {
		CueSchema      string                     `json:"cue_schema"`
		InteractionRef string                     `json:"interaction_ref"`
		Response       framingInputResponseWireV2 `json:"response"`
	}{header.CueSchema, header.InteractionRef, response})
	if err != nil {
		return preparedOperatorAnswer{}, err
	}
	blobs := [][]byte{}
	if response.Action == "submit_alternate" {
		blobs = append(blobs, alternateBytes)
		blobs = append(blobs, attachmentBytes...)
	}
	return preparedOperatorAnswer{Canonical: accepted, PrivateBlobs: blobs, Action: response.Action}, nil
}
