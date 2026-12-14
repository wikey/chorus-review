package catalog

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/wikey/chorus-review/internal/store"
)

const (
	ReviewBundleArtifactType = "chorus-review.review-bundle.v1"
	MaxReviewBundleBytes     = 16_777_216
	MaxPresentedSourceBytes  = 1_048_576
	MaxPresentedTotalBytes   = 4_194_304
	MaxPresentedSources      = 64
)

type ReviewBundleV1 struct {
	ReviewBundleVersion int             `yaml:"review_bundle_version" json:"review_bundle_version"`
	SourceBaseDir       string          `yaml:"source_base_dir" json:"source_base_dir"`
	Sources             []SourceItemV2  `yaml:"sources" json:"sources"`
	GoalContract        *SupportBinding `yaml:"goal_contract" json:"goal_contract,omitempty"`
	ProjectGuidance     *SupportBinding `yaml:"project_guidance" json:"project_guidance,omitempty"`
}

func DecodeReviewBundleV1(data []byte) (ReviewBundleV1, error) {
	var value ReviewBundleV1
	if err := decodeStrictYAML(data, &value); err != nil {
		return value, err
	}
	if value.ReviewBundleVersion != 1 || !cleanAbsoluteMemberPath(value.SourceBaseDir) || len(value.Sources) > MaxPresentedSources {
		return value, errors.New("invalid Review Bundle v1 authority")
	}
	seen := map[string]bool{}
	native := value.ProjectGuidance != nil && value.ProjectGuidance.Type == "cr-native"
	for _, source := range value.Sources {
		if source.SourceRef == "" || source.ArtifactRole == "" || seen[source.SourceRef] || (source.File == "") == (source.BlobRef == "") {
			return value, errors.New("invalid or duplicate Review Bundle v1 source")
		}
		if native && (source.SourceRef == "project-guidance" || source.ArtifactRole == "project-guidance" || source.SourceRef == value.ProjectGuidance.SourceRef && source.ArtifactRole != "project-guidance-input") {
			return value, errors.New("invalid cr-native project-guidance source identity")
		}
		seen[source.SourceRef] = true
	}
	for kind, binding := range map[string]*SupportBinding{"goal": value.GoalContract, "guidance": value.ProjectGuidance} {
		if binding == nil {
			continue
		}
		if !seen[binding.SourceRef] || kind == "goal" && !GoalAdapterIdentityValid(binding.Type) || kind == "guidance" && (binding.Type != "speckit" && binding.Type != "cr-native") {
			return value, fmt.Errorf("invalid Review Bundle v1 %s support binding", kind)
		}
	}
	return value, nil
}

const (
	maxReportedUnavailable = 5
	maxQuotedSourceRef     = 80
)

// SourcePolicyError reports a byte refusal; bundle count remains a decode error.
type SourcePolicyError struct {
	kind, entry        string
	ceiling, allowance int64
	unavailableCount   int
	unavailable        []string
}

func (e *SourcePolicyError) Error() string {
	var reason string
	if e.kind == "aggregate" {
		reason = fmt.Sprintf("presented source aggregate exceeds %d bytes (tested allowance %d bytes for %s)", e.ceiling, e.allowance, e.entry)
	} else {
		reason = fmt.Sprintf("presented source %s exceeds %d bytes (%s; tested allowance %d bytes)", e.entry, e.ceiling, e.kind, e.allowance)
	}
	if e.unavailableCount > 0 {
		reason += fmt.Sprintf("; earlier unavailable sources: %d (%s)", e.unavailableCount, strings.Join(e.unavailable, ", "))
		if omitted := e.unavailableCount - len(e.unavailable); omitted > 0 {
			reason += fmt.Sprintf("; %d omitted", omitted)
		}
	}
	return reason
}

func presentedEntryLabel(ordinal int, ref string) string {
	label := fmt.Sprintf("entry %d", ordinal)
	if len(ref) <= maxQuotedSourceRef-2 {
		if quoted := strconv.QuoteToASCII(ref); len(quoted) <= maxQuotedSourceRef {
			label += " " + quoted
		}
	}
	return label
}

func materializeReviewBundle(bundle ReviewBundleV1, ledger *captureLedger, resolveBlob func(string, int64) ([]byte, store.ContentRef, error)) ([]MaterializedSource, error) {
	durableRefs := map[string]bool{}
	for _, item := range bundle.Sources {
		durableRefs[item.SourceRef] = true
	}
	aliases := map[string]bool{}
	out := make([]MaterializedSource, 0, len(bundle.Sources))
	var total int64
	var unavailableCount int
	var unavailable []string
	for index, item := range bundle.Sources {
		allowance := min(int64(MaxPresentedSourceBytes), MaxPresentedTotalBytes-total)
		alias := fmt.Sprintf("S%d", index+1)
		for durableRefs[alias] || aliases[alias] {
			alias = "_" + alias
		}
		aliases[alias] = true
		source := MaterializedSource{SourceRef: item.SourceRef, RequestAlias: alias, ArtifactRole: item.ArtifactRole}
		var data []byte
		var captureErr error
		if item.BlobRef != "" {
			source.SelectionKind, source.PresentedBlobRef = "blob", item.BlobRef
			data, _, captureErr = resolveBlob(item.BlobRef, allowance)
		} else {
			readPath, err := resolveSourcePath(bundle.SourceBaseDir, item.File)
			if err != nil {
				return nil, err
			}
			source.SelectionKind, source.ConfiguredPath, source.ReadPath = "file", item.File, readPath
			data, _, captureErr = ledger.captureWithLimit(readPath, "", capturePresentedSource, allowance, true)
		}
		length := int64(len(data))
		if errors.Is(captureErr, ErrConfigurationInputOversized) || errors.Is(captureErr, store.ErrBlobOversized) || captureErr == nil && length > allowance {
			kind, ceiling := "per_source_"+source.SelectionKind, int64(MaxPresentedSourceBytes)
			if allowance < MaxPresentedSourceBytes {
				kind, ceiling = "aggregate", MaxPresentedTotalBytes
			}
			return nil, &SourcePolicyError{kind: kind, entry: presentedEntryLabel(index+1, item.SourceRef), ceiling: ceiling, allowance: allowance, unavailableCount: unavailableCount, unavailable: unavailable}
		}
		if captureErr != nil {
			source.UnavailableError = captureErr.Error()
			unavailableCount++
			if len(unavailable) < maxReportedUnavailable {
				unavailable = append(unavailable, presentedEntryLabel(index+1, item.SourceRef))
			}
		} else {
			// length <= allowance <= remaining, so addition cannot wrap.
			total += length
			source.Content = data
		}
		out = append(out, source)
	}
	return out, nil
}
