package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
)

type optionsEvaluationCallV8 struct {
	call       stageCall
	envelope   request.ExecutorRequestV8
	wire       []byte
	requestRef store.ContentRef
	input      request.OptionsEvaluationInputV8
}
type optionsEvaluationsResponseV8 struct {
	Evaluations []struct {
		CandidateRef    string            `json:"candidate_ref"`
		Classifications map[string]string `json:"classifications"`
		Rationale       string            `json:"rationale"`
	} `json:"evaluations"`
}

func optionsEvaluationParsersV8(schema []byte, input request.OptionsEvaluationInputV8) (func([]byte) (any, error), func(any) error) {
	parse := func(raw []byte) (any, error) {
		if _, e := responsecontract.Validate(schema, raw); e != nil {
			return nil, e
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		var value optionsEvaluationsResponseV8
		if e := decoder.Decode(&value); e != nil {
			return nil, e
		}
		var extra any
		if e := decoder.Decode(&extra); e != io.EOF {
			return nil, errors.New("Options evaluation result has trailing data")
		}
		return value, nil
	}
	semantic := func(raw any) error {
		response, ok := raw.(optionsEvaluationsResponseV8)
		if !ok || len(response.Evaluations) != len(input.PeerCandidates) {
			return errors.New("Options evaluation lacks exactly one judgment per admitted peer")
		}
		aliases := map[string]bool{}
		for _, peer := range input.PeerCandidates {
			aliases[peer.CandidateRef] = true
		}
		seen := map[string]bool{}
		for _, item := range response.Evaluations {
			if !aliases[item.CandidateRef] || seen[item.CandidateRef] || len(item.Classifications) != len(input.Criteria) || item.Rationale == "" {
				return errors.New("Options evaluation has foreign, duplicate or incomplete peer judgment")
			}
			seen[item.CandidateRef] = true
			for _, criterion := range input.Criteria {
				v := item.Classifications[criterion]
				if v != "yes" && v != "no" && v != "unclear" {
					return errors.New("Options evaluation lacks one selected rubric classification")
				}
			}
		}
		return nil
	}
	return parse, semantic
}

func prepareOptionsEvaluationCallV8(reader *store.Store, state State, resolution ConfigurationResolutionV8, p catalog.PreparedConfigurationV3, selected selectedOptionsFrameV8, principal ballotRoleAuthorityV8, unitIndex, memberIndex, memberCount, number int, at time.Time, peers []request.OptionsEvaluationPeerV8) (optionsEvaluationCallV8, error) {
	fail := func(e error) (optionsEvaluationCallV8, error) { return optionsEvaluationCallV8{}, e }
	if number < 1 {
		return fail(errors.New("Options evaluation lacks one selected call identity"))
	}
	if principal.Pin.BlobRef == "" {
		return fail(errors.New("Options evaluation lacks its recorded pin"))
	}
	task := fmt.Sprintf("options-evaluate-%06d", number)
	construction, semantic, e := optionsEvaluationInputsV8(reader, state, resolution, p, selected, principal, unitIndex, memberIndex, memberCount, task, peers)
	if e != nil {
		return fail(e)
	}
	mapping, e := catalog.GenerationContractForContext(catalog.FramedOptionEvaluationsArtifactTypeV2, catalog.ContextOptionEvaluationsV2)
	if e != nil {
		return fail(e)
	}
	compatible := []string{}
	for _, target := range resolution.CapturedTargetRegistry {
		for _, projection := range target.SupportedProjectionRefs {
			if projection == mapping.ProjectionRef {
				compatible = append(compatible, target.TargetRef)
				break
			}
		}
	}
	assembly := []ArtifactRef{{ConfigurationResolutionArtifactV8, state.Configuration.Resolution.Content}}
	for _, ref := range construction.ConstructionInputRefs {
		assembly = append(assembly, ArtifactRef{ref.ArtifactType, ref.Content})
	}
	assignment := AssignmentV1{AssignmentSchema: AssignmentArtifactV1, AssignmentRef: fmt.Sprintf("assignment-%06d", number), ConfigurationResolutionRef: state.Configuration.Resolution.Content, StageRef: "options", StepRef: "options_evaluate", TaskRef: task, MemberID: principal.Role.RoleID, RoleID: principal.Role.RoleID, RoleInstructionRef: principal.Resolved.RoleInstructionRef, CanonicalResponseContractRef: construction.CanonicalResponseContractRef, GenerationProjectionRef: construction.GenerationProjectionRef, ProjectionRef: mapping.ProjectionRef, ConstructionInputRefs: assembly, TargetPolicySource: "approved_downstream_pin", AutomaticTargetAliases: []string{}, AutomaticTargetRefs: []string{}, ApprovedDownstreamPinRef: &principal.Pin, CompatibleRegistryTargetRefs: compatible, RequiredDownstreamProjectionRefs: []string{}, ReviewMemberCompatibleTargetRefs: []string{}, FallbackToleranceLimit: 0, FallbackUnitsConsumed: 0, FallbackUnitsRemaining: 0, AttemptNumber: 1}
	assignmentRef, e := putJSON(reader, assignment)
	if e != nil {
		return fail(e)
	}
	decision := AssignmentDecisionV1{DecisionSchema: AssignmentDecisionArtifactV1, DecisionRef: fmt.Sprintf("decision-%06d", number), AssignmentRef: assignmentRef, Source: "profile_policy", Action: "dispatch_profile_target", SelectedTargetRef: principal.Target.TargetRef, CommittedAt: at.UTC().Format(time.RFC3339Nano)}
	decisionRef, e := putJSON(reader, decision)
	if e != nil {
		return fail(e)
	}
	construction.AssignmentRef, construction.AssignmentDecisionRef = assignmentRef, decisionRef
	envelope, wire, e := request.BuildFramedOptionsEvaluationV8(construction, semantic)
	if e != nil {
		return fail(e)
	}
	requestRef, e := reader.PutBlob(wire)
	if e != nil {
		return fail(e)
	}
	bundle, e := readJSON[BundleBindingV1](reader, resolution.BundleBindingRef)
	if e != nil {
		return fail(e)
	}
	parse, admit := optionsEvaluationParsersV8(construction.CanonicalSchema, semantic)
	call := stageCall{TaskRef: task, StageRef: "options", Role: principal.Role.RoleID, Target: principal.Target, ContractType: catalog.FramedOptionEvaluationsArtifactTypeV2, ContextRef: catalog.ContextOptionEvaluationsV2, Contract: construction.CanonicalSchema, AssignmentID: assignment.AssignmentRef, AssignmentRef: assignmentRef, DecisionRef: decisionRef, CompatibleTargetRefs: compatible, ResolvedTargetRef: principal.TargetRef, BundleBinding: bundle, Parse: parse, Semantic: admit}
	return optionsEvaluationCallV8{call: call, envelope: envelope, wire: wire, requestRef: requestRef, input: semantic}, nil
}
