package run

import (
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/deliberate"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// These operands project a closed ballot publication. They do not authorize a call.
type semanticQuestionOperandsV8 struct {
	selected selectedRawBallotV8
	waveRef  store.ContentRef
	task     request.SemanticQuestionsTaskInput
	sources  []request.PresentedSourceV2
}

func readSemanticQuestionOperandsV8(reader *store.Store, state State) (semanticQuestionOperandsV8, error) {
	var result semanticQuestionOperandsV8
	ballots, questions := stepByRef(&state, "framing_ballots"), stepByRef(&state, "framing_questions")
	if ballots == nil || ballots.Status != "completed" || questions == nil || questions.StageRef != "framing" || questions.Status != "running" || state.PendingInteraction != nil {
		return result, errors.New("Questions task lacks closed ballots and its open current step")
	}
	for _, input := range questions.Inputs {
		if input.ArtifactType == rawBallotWaveV2Type {
			result.waveRef = input.Content
			break
		}
	}
	if result.waveRef.BlobRef == "" {
		return result, errors.New("Questions task lacks its recorded ballot publication")
	}
	selected, err := readSelectedBallotInputV8(reader, state)
	if err != nil {
		return result, err
	}
	wave, err := readJSON[rawBallotWaveV2](reader, result.waveRef)
	if err != nil {
		return result, err
	}
	result.selected = selected
	result.task = request.SemanticQuestionsTaskInput{Findings: selected.Input.Findings, Ballots: []request.SemanticQuestionsBallotInput{}, SupportAliases: map[string]deliberate.CounselSourceLocation{}}
	for i, finding := range selected.Input.Findings {
		result.task.SupportAliases["finding:"+finding.Finding.StableFindingRef] = deliberate.CounselSourceLocation{ContentRef: selected.InputRef, Pointer: fmt.Sprintf("/findings/%d", i)}
	}
	for _, ref := range wave.BallotRefs {
		ballot, err := readJSON[rawFindingBallotV2](reader, ref)
		if err != nil {
			return result, err
		}
		response, err := readJSON[deliberate.RawFindingBallotResponse](reader, ballot.ResponseRef)
		if err != nil {
			return result, err
		}
		alias := "ballot:" + ballot.RoleID
		result.task.Ballots = append(result.task.Ballots, request.SemanticQuestionsBallotInput{Alias: alias, RoleRef: ballot.RoleID, BallotRef: ref, Response: response})
		result.task.SupportAliases[alias] = deliberate.CounselSourceLocation{ContentRef: ballot.ResponseRef}
	}
	result.sources, err = semanticQuestionSourcesV8(reader, state, selected, result.task.SupportAliases)
	return result, err
}

func semanticQuestionSourcesV8(reader *store.Store, state State, selected selectedRawBallotV8, aliases map[string]deliberate.CounselSourceLocation) ([]request.PresentedSourceV2, error) {
	allowed, shown := map[store.ContentRef]bool{}, map[store.ContentRef]bool{}
	for _, ref := range selected.Sources {
		allowed[ref] = true
	}
	presented := []request.PresentedSourceV2{}
	for _, source := range state.SourcePackage.SourceRecords {
		if source.Materialization.Content == nil || !allowed[*source.Materialization.Content] {
			continue
		}
		ref := *source.Materialization.Content
		data, err := reader.ReadBlob(ref)
		if err != nil {
			return nil, err
		}
		presented = append(presented, request.PresentedSourceV2{DurableSourceRef: source.SourceRef, Alias: source.RequestAlias, ArtifactRole: source.ArtifactRole, Content: data})
		aliases["source:"+source.RequestAlias] = deliberate.CounselSourceLocation{ContentRef: ref}
		shown[ref] = true
	}
	choice := stepByRef(&state, "framing_input")
	for i, ref := range selected.Sources {
		if shown[ref] {
			continue
		}
		rooted := false
		for _, input := range choice.Inputs {
			rooted = rooted || input.ArtifactType == "chorus-review.framing-attachment.v1" && input.Content == ref
		}
		if !rooted {
			return nil, errors.New("Questions source lacks its recorded presentation metadata")
		}
		data, err := reader.ReadBlob(ref)
		if err != nil {
			return nil, err
		}
		alias := fmt.Sprintf("framing-attachment-%03d", i+1)
		presented = append(presented, request.PresentedSourceV2{DurableSourceRef: "attachment:" + ref.BlobRef, Alias: alias, ArtifactRole: "operator-attachment-base64", Content: []byte("base64:" + base64.StdEncoding.EncodeToString(data))})
		aliases["source:"+alias] = deliberate.CounselSourceLocation{ContentRef: ref}
		shown[ref] = true
	}
	data, err := reader.ReadBlob(selected.InputRef)
	if err != nil {
		return nil, err
	}
	presented = append(presented, request.PresentedSourceV2{DurableSourceRef: "selected-framing-input", Alias: "selected-framing-input", ArtifactRole: "framing-input", Content: data})
	aliases["selected-framing-input"] = deliberate.CounselSourceLocation{ContentRef: selected.InputRef}
	return presented, nil
}

// Only the explicit role's current approved target is inherited, not its persona.
func readSemanticQuestionPrincipalV8(reader *store.Store, state State, resolution ConfigurationResolutionV8) (ballotRoleAuthorityV8, error) {
	var result ballotRoleAuthorityV8
	if reviewAuthorityPinV8(state) == nil {
		return result, errors.New("Questions target lacks current Review approval")
	}
	authorityView, err := readReviewAuthorityV8(reader, state)
	if err != nil {
		return result, err
	}
	roleID := resolution.EffectiveProfile.QuestionReviewRole
	var targetID string
	for _, member := range authorityView.FrozenRoster {
		if member.RoleID == roleID {
			targetID = member.DownstreamTargetRef
			break
		}
	}
	if targetID == "" {
		return result, errors.New("Questions role lacks its approved Review target")
	}
	result.Role, result.Pin = catalog.Role{RoleID: roleID}, authorityView.Pin
	for _, role := range resolution.ResolvedRoles {
		if role.RoleID == roleID {
			result.Resolved = role
			break
		}
	}
	if result.Resolved.RoleID == "" {
		return result, errors.New("Questions role lacks captured provenance")
	}
	for _, target := range resolution.CapturedTargetRegistry {
		if target.TargetRef != targetID {
			continue
		}
		result.TargetRef = target.ResolvedTargetRef
		result.Target, err = readJSON[catalog.ResolvedTarget](reader, target.ResolvedTargetRef)
		return result, err
	}
	return result, errors.New("Questions approved target is outside captured targets")
}
