package run

import (
	"encoding/json"
	"errors"
	"github.com/wikey/chorus-review/internal/store"
)

var registeredForkConstructionTypes = map[string]bool{ForkConstructionArtifactV2: true}

func RegisteredForkConstructionType(artifactType string) bool {
	return registeredForkConstructionTypes[artifactType]
}
func ValidateForkConstructionArtifact(artifactType string, data []byte) error {
	if artifactType != ForkConstructionArtifactV2 {
		return errors.New("unregistered fork construction")
	}
	var value ForkConstructionV2
	if json.Unmarshal(data, &value) != nil {
		return errors.New("invalid fork construction JSON")
	}
	return ValidateForkConstructionV2(value)
}

type ForkConstructionV2 struct {
	ConstructionSchema                  string             `json:"construction_schema"`
	ConstructionKind                    string             `json:"construction_kind"`
	SourceKind                          string             `json:"source_kind"`
	SourceRunID                         string             `json:"source_run_id"`
	SourceRevision                      int                `json:"source_revision"`
	SourceStateDigest                   string             `json:"source_state_digest"`
	SourceArchiveDigest                 *string            `json:"source_archive_digest"`
	InheritedConfigurationResolutionRef store.ContentRef   `json:"inherited_configuration_resolution_ref"`
	InheritedReviewBundleRef            store.ContentRef   `json:"inherited_review_bundle_ref"`
	InheritedSourceContentRefs          []store.ContentRef `json:"inherited_source_content_refs"`
	InheritedBundleBindingRef           store.ContentRef   `json:"inherited_bundle_binding_ref"`
	Substitutions                       []any              `json:"substitutions"`
}

func ValidateForkConstructionV2(value ForkConstructionV2) error {
	if value.ConstructionSchema != ForkConstructionArtifactV2 || value.ConstructionKind != "exact_snapshot" || value.SourceKind != "live_run" && value.SourceKind != "portable_archive" || !runIDPattern.MatchString(value.SourceRunID) || value.SourceRevision < 1 || !digestPattern.MatchString(value.SourceStateDigest) || !validContentRef(value.InheritedConfigurationResolutionRef) || !validContentRef(value.InheritedReviewBundleRef) || !validContentRef(value.InheritedBundleBindingRef) || value.InheritedSourceContentRefs == nil || len(value.Substitutions) != 0 {
		return errors.New("invalid exact-snapshot fork construction")
	}
	if value.SourceKind == "portable_archive" {
		if value.SourceArchiveDigest == nil || !digestPattern.MatchString(*value.SourceArchiveDigest) {
			return errors.New("archive fork construction lacks archive digest")
		}
	} else if value.SourceArchiveDigest != nil {
		return errors.New("live fork construction carries archive digest")
	}
	for _, ref := range value.InheritedSourceContentRefs {
		if !validContentRef(ref) {
			return errors.New("fork construction source content ref is invalid")
		}
	}
	return nil
}

func ValidateForkConstructionAgainstState(value ForkConstructionV2, state State) error {
	origin := state.Run.Origin
	if value.SourceKind != origin.SourceKind || value.SourceRunID != origin.SourceRunID || value.SourceRevision != origin.SourceRevision || value.SourceStateDigest != origin.SourceStateDigest || value.InheritedConfigurationResolutionRef != state.Configuration.Resolution.Content || value.InheritedReviewBundleRef != state.SourcePackage.ReviewBundleContent || value.InheritedBundleBindingRef != state.Configuration.BundleBinding.Content {
		return errors.New("fork construction differs from state origin or inherited meaning")
	}
	if value.SourceKind == "portable_archive" {
		if value.SourceArchiveDigest == nil || *value.SourceArchiveDigest != origin.SourceArchiveDigest {
			return errors.New("fork archive digest mismatch")
		}
	} else if value.SourceArchiveDigest != nil {
		return errors.New("live fork carries archive digest")
	}
	expected := []store.ContentRef{}
	for _, source := range state.SourcePackage.SourceRecords {
		if source.Materialization.Content != nil {
			expected = append(expected, *source.Materialization.Content)
		}
	}
	if len(expected) != len(value.InheritedSourceContentRefs) {
		return errors.New("fork source closure mismatch")
	}
	for i := range expected {
		if expected[i] != value.InheritedSourceContentRefs[i] {
			return errors.New("fork source content mismatch")
		}
	}
	return nil
}
