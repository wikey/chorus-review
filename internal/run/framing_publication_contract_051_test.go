package run

import (
	"encoding/json"
	"testing"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/responsecontract"
	"github.com/wikey/chorus-review/internal/store"
	productschema "github.com/wikey/chorus-review/schemas"
)

func TestReviewApprovalRequiresSelectedRoleV8(t *testing.T) {
	prepared := []catalog.PreparedRole{{Role: catalog.Role{RoleID: "reviewer"}}}
	roles := []roleResult{{}}
	candidate := buildReviewCandidateFromRoles(prepared, nil, 1, func(string) []string { return nil }, roles, store.ContentRef{}, store.ContentRef{}, 1)
	if candidate.Composition.Coherent || candidate.Composition.ApprovalReady || candidate.Composition.SelectedCount != 0 {
		t.Fatalf("zero-result Review was approvable: %+v", candidate.Composition)
	}
	if canOmitReviewRoleV8(catalog.ProfileV3{}, candidate, "reviewer") {
		t.Fatal("minimum-one sole role was advertised as omittable")
	}
	omitted := buildAdjustedReviewCandidateFromSeed(candidate, roles, store.ContentRef{}, map[string]bool{"reviewer": true}, "omit_role")
	if omitted.Composition.ApprovalReady || omitted.Composition.Coherent || omitted.Composition.SelectedCount != 0 {
		t.Fatalf("omitting the only role satisfied minimum-one Review: %+v", omitted.Composition)
	}
	roles[0].Operator = &operatorResult{Role: "reviewer", DownstreamTargetRef: "target", StructuredValueRef: store.ContentRef{BlobRef: "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", ByteLength: 1}}
	selected := buildReviewCandidateFromRoles(prepared, nil, 1, func(string) []string { return nil }, roles, store.ContentRef{}, store.ContentRef{}, 2)
	if !selected.Composition.ApprovalReady || selected.Composition.SelectedCount != 1 {
		t.Fatalf("admitted sole role did not satisfy minimum-one Review: %+v", selected.Composition)
	}
}

func TestFramingV2WrappersKeepProductionSeparateFromSelectionAndState(t *testing.T) {
	ref := store.ContentRef{BlobRef: "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", ByteLength: 1}
	cells := []struct {
		name, schema string
		value        any
	}{
		{"Framing-only output", "framing-output-v2.schema.json", framingOutputWireV2{Schema: framingOutputV2, FramingInputRef: ref, SelectionRef: ref, ConfigurationRef: ref, FramingStrategy: "component_preserving_chorus", PortfolioRef: &ref}},
	}
	for _, cell := range cells {
		t.Run(cell.name, func(t *testing.T) {
			shape, err := productschema.Read(cell.schema)
			if err != nil {
				t.Fatal(err)
			}
			wire, err := json.Marshal(cell.value)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = responsecontract.Validate(shape, wire); err != nil {
				t.Fatal(err)
			}
			var decoded map[string]any
			if json.Unmarshal(wire, &decoded) != nil {
				t.Fatal("invalid typed wire")
			}
			decoded["production_state_ref"] = ref
			stale, _ := json.Marshal(decoded)
			if _, err = responsecontract.Validate(shape, stale); err == nil {
				t.Fatal("State/checkpoint wrapper field was admitted")
			}
			delete(decoded, "production_state_ref")
			decoded["single_recommendation_ref"] = ref
			invalid, _ := json.Marshal(decoded)
			if _, err = responsecontract.Validate(shape, invalid); err == nil {
				t.Fatal("native portfolio output also claimed proposer production")
			}
		})
	}
}
