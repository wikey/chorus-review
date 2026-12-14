package deliberate

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/wikey/chorus-review/internal/normalize"
	"github.com/wikey/chorus-review/internal/store"
)

const ReviewContextSchema = "chorus-review.review-context.v1"
const FramingInputSchemaV2 = "chorus-review.framing-input.v2"

// ReviewContext records the frozen Review's ordered role results and sources;
// it does not contain a saved run State or authorize a second Review selection.
type ReviewRoleOutcome struct {
	RoleID            string             `json:"role_id"`
	Status            string             `json:"status"`
	SelectedResultRef *store.ContentRef  `json:"selected_result_ref,omitempty"`
	EvidenceRefs      []store.ContentRef `json:"evidence_refs"`
	FailureRefs       []store.ContentRef `json:"failure_refs"`
	DiagnosticsRefs   []store.ContentRef `json:"diagnostics_refs"`
}

type ReviewContext struct {
	Schema                string              `json:"context_schema"`
	ReviewRecordRef       store.ContentRef    `json:"review_record_ref"`
	NormalizedFindingsRef store.ContentRef    `json:"normalized_findings_ref"`
	Roles                 []ReviewRoleOutcome `json:"roles"`
	SourceRefs            []store.ContentRef  `json:"source_refs"`
	FailedSlots           []string            `json:"failed_slots"`
	Diagnostics           []string            `json:"diagnostics"`
	DiagnosticsRefs       []store.ContentRef  `json:"diagnostics_refs"`
}

type FramingFinding struct {
	Finding      normalize.Finding  `json:"finding"`
	EvidenceRefs []store.ContentRef `json:"evidence_refs"`
	SourceRefs   []store.ContentRef `json:"source_refs"`
}

type FramingSourceBinding struct {
	SourceRef  string
	ContentRef store.ContentRef
}

// FramingInputV2 replaces the donor's State-era source-map binding with the
// exact captured Review Bundle. Findings retain the original Review order.
type FramingInputV2 struct {
	Schema           string           `json:"framing_input_schema"`
	ReviewContextRef store.ContentRef `json:"review_context_ref"`
	ReviewBundleRef  store.ContentRef `json:"review_bundle_ref"`
	Findings         []FramingFinding `json:"findings"`
}

func ProjectReviewFindings(findings []normalize.Finding, roles []ReviewRoleOutcome, sources []FramingSourceBinding) ([]FramingFinding, error) {
	roleValues := map[string]store.ContentRef{}
	for _, role := range roles {
		if role.RoleID == "" {
			return nil, errors.New("empty Review role")
		}
		if _, duplicate := roleValues[role.RoleID]; duplicate {
			return nil, errors.New("duplicate Review role")
		}
		if role.Status == "selected" && role.SelectedResultRef != nil {
			roleValues[role.RoleID] = *role.SelectedResultRef
		} else if role.Status == "omitted" && role.SelectedResultRef == nil {
			roleValues[role.RoleID] = store.ContentRef{}
		} else {
			return nil, errors.New("Review role selection differs from frozen roster")
		}
	}
	sourceValues := map[string]store.ContentRef{}
	for _, source := range sources {
		if source.SourceRef == "" || source.ContentRef.BlobRef == "" {
			return nil, errors.New("invalid Framing source binding")
		}
		if _, duplicate := sourceValues[source.SourceRef]; duplicate {
			return nil, errors.New("duplicate Framing source binding")
		}
		sourceValues[source.SourceRef] = source.ContentRef
	}
	projected := make([]FramingFinding, 0, len(findings))
	for _, finding := range findings {
		seenRoles := map[string]bool{}
		seenEvidence := map[store.ContentRef]bool{}
		evidence := []store.ContentRef{}
		for _, positions := range [][]normalize.Position{finding.SourcePositions, finding.DuplicatePositions} {
			for _, position := range positions {
				if seenRoles[position.Role] {
					continue
				}
				value, exists := roleValues[position.Role]
				if !exists || value.BlobRef == "" {
					return nil, errors.New("Framing finding lacks selected Review evidence")
				}
				seenRoles[position.Role] = true
				if !seenEvidence[value] {
					evidence = append(evidence, value)
					seenEvidence[value] = true
				}
			}
		}
		if len(evidence) == 0 {
			return nil, errors.New("Framing finding lacks Review provenance")
		}
		sourceRefs := []store.ContentRef{}
		seenSources := map[string]bool{}
		for _, grounding := range finding.Grounding {
			if grounding.SelectedSourceRef == "" || seenSources[grounding.SelectedSourceRef] {
				continue
			}
			ref, exists := sourceValues[grounding.SelectedSourceRef]
			if !exists {
				return nil, errors.New("Framing finding names an uncaptured source")
			}
			seenSources[grounding.SelectedSourceRef] = true
			sourceRefs = append(sourceRefs, ref)
		}
		projected = append(projected, FramingFinding{Finding: finding, EvidenceRefs: evidence, SourceRefs: sourceRefs})
	}
	return projected, nil
}

func ValidateFramingInputV2(value FramingInputV2, selected bool) error {
	if value.Schema != FramingInputSchemaV2 || value.ReviewContextRef.BlobRef == "" || value.ReviewBundleRef.BlobRef == "" || value.Findings == nil || selected && len(value.Findings) == 0 {
		return errors.New("incomplete selected Framing input")
	}
	seen := map[string]bool{}
	for _, finding := range value.Findings {
		id := finding.Finding.StableFindingRef
		if id == "" || seen[id] || finding.Finding.CanonicalizedFields == nil || finding.Finding.SourcePositions == nil || finding.Finding.DuplicatePositions == nil || finding.Finding.Grounding == nil || len(finding.EvidenceRefs) == 0 || finding.SourceRefs == nil {
			return errors.New("Framing finding lacks source-backed evidence")
		}
		seen[id] = true
	}
	return nil
}

func DecodeFramingInputV2(data []byte, selected bool) (FramingInputV2, error) {
	var value FramingInputV2
	if err := ValidateFramingJSON(data); err != nil {
		return FramingInputV2{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return FramingInputV2{}, err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return FramingInputV2{}, errors.New("Framing input must contain one JSON value")
	}
	if err := ValidateFramingInputV2(value, selected); err != nil {
		return FramingInputV2{}, err
	}
	return value, nil
}

type FramingByteEnvelope struct {
	MediaType  string `json:"media_type"`
	Encoding   string `json:"encoding"`
	ByteLength int64  `json:"byte_length"`
	SHA256     string `json:"sha256"`
	Data       string `json:"data"`
}

type FramingAlternateEnvelope struct {
	FramingByteEnvelope
	Attachments        []FramingByteEnvelope `json:"attachments,omitempty"`
	DraftingProvenance json.RawMessage       `json:"drafting_provenance,omitempty"`
}

func framingContentRef(ref store.ContentRef) bool {
	if ref.ByteLength < 0 || len(ref.BlobRef) != 71 || !strings.HasPrefix(ref.BlobRef, "sha256:") {
		return false
	}
	_, err := hex.DecodeString(ref.BlobRef[7:])
	return err == nil
}

func FramingFindingRefs(value FramingInputV2) []string {
	refs := make([]string, len(value.Findings))
	for i, finding := range value.Findings {
		refs[i] = finding.Finding.StableFindingRef
	}
	return refs
}

func FramingAvailableSourceRefs(value FramingInputV2, context ReviewContext) []store.ContentRef {
	out := []store.ContentRef{}
	seen := map[store.ContentRef]bool{}
	for _, source := range context.SourceRefs {
		if !seen[source] {
			out, seen[source] = append(out, source), true
		}
	}
	for _, finding := range value.Findings {
		for _, source := range finding.SourceRefs {
			if !seen[source] {
				out, seen[source] = append(out, source), true
			}
		}
	}
	return out
}

// ValidateFramingJSON preserves exact JSON meaning before strict typed decode.
// A duplicate key cannot disappear during the subsequent schema validation.
func ValidateFramingJSON(data []byte) error {
	if !utf8.Valid(data) {
		return errors.New("invalid UTF-8 JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var consume func() error
	consume = func() error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		opening, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch opening {
		case '{':
			seen := map[string]bool{}
			for decoder.More() {
				key, e := decoder.Token()
				if e != nil {
					return e
				}
				name, ok := key.(string)
				if !ok || seen[name] {
					return fmt.Errorf("invalid/duplicate JSON key %v", key)
				}
				seen[name] = true
				if e = consume(); e != nil {
					return e
				}
			}
			if end, e := decoder.Token(); e != nil || end != json.Delim('}') {
				return errors.New("invalid JSON object closure")
			}
		case '[':
			for decoder.More() {
				if e := consume(); e != nil {
					return e
				}
			}
			if end, e := decoder.Token(); e != nil || end != json.Delim(']') {
				return errors.New("invalid JSON array closure")
			}
		default:
			return errors.New("unexpected JSON delimiter")
		}
		return nil
	}
	if err := consume(); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("multiple or invalid JSON values")
	}
	return nil
}

func DecodeFramingEnvelope(envelope FramingByteEnvelope) ([]byte, error) {
	if strings.TrimSpace(envelope.MediaType) == "" || envelope.Encoding != "base64" || envelope.ByteLength < 0 {
		return nil, errors.New("invalid Framing byte envelope")
	}
	data, err := base64.StdEncoding.Strict().DecodeString(envelope.Data)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	if int64(len(data)) != envelope.ByteLength || "sha256:"+hex.EncodeToString(digest[:]) != envelope.SHA256 {
		return nil, fmt.Errorf("Framing envelope length/digest mismatch")
	}
	return data, nil
}
