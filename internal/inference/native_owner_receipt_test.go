package inference

import (
	"encoding/json"
	"strings"
	"testing"
)

func nativeOwnerBindingFixture057() NativeOwnerBinding {
	return NativeOwnerBinding{RunID: "controlled-run", AssignmentRef: "sha256:" + strings.Repeat("a", 64), AssignmentLength: 381, AttemptID: "attempt-controlled",
		AttemptNonce: "00112233445566778899aabbccddeeff", EntrySequence: 7, EntrySHA256: strings.Repeat("b", 64), RecipeID: "controlled-recipe"}
}

func TestNativeOwnerReceiptBinding057(t *testing.T) {
	b := nativeOwnerBindingFixture057()
	exact := NativeOwnerReceipt{Kind: nativeOwnerScopedReceiptV2, AttemptID: b.AttemptNonce, ClientRef: "fixture", Trigger: "selected_exit", NonGroup: "unknown", SampleNS: 190, Binding: &b}
	encode := func(r NativeOwnerReceipt) []byte {
		t.Helper()
		raw, e := json.Marshal(r)
		if e != nil {
			t.Fatal(e)
		}
		return raw
	}
	raw := encode(exact)
	got, err := decodeNativeOwnerReceipt(raw, b, "fixture")
	if err != nil || got.Binding == nil || *got.Binding != b || got.LiveMembers != 0 || got.NonGroup != "unknown" {
		t.Fatalf("bound receipt refused: %+v %v", got, err)
	}
	for _, tc := range []struct {
		name  string
		cross func(*NativeOwnerBinding)
	}{
		{"run", func(x *NativeOwnerBinding) { x.RunID = "other-run" }},
		{"assignment", func(x *NativeOwnerBinding) { x.AssignmentRef = "sha256:" + strings.Repeat("c", 64) }},
		{"assignment length", func(x *NativeOwnerBinding) { x.AssignmentLength++ }},
		{"attempt", func(x *NativeOwnerBinding) { x.AttemptID = "other-attempt" }},
		{"nonce", func(x *NativeOwnerBinding) { x.AttemptNonce = strings.Repeat("d", 32) }},
		{"entry sequence", func(x *NativeOwnerBinding) { x.EntrySequence++ }},
		{"entry bytes", func(x *NativeOwnerBinding) { x.EntrySHA256 = strings.Repeat("d", 64) }},
		{"recipe", func(x *NativeOwnerBinding) { x.RecipeID = "other-recipe" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expected := b
			tc.cross(&expected)
			if got, err := decodeNativeOwnerReceipt(raw, expected, "fixture"); err == nil || got.Binding != nil {
				t.Fatalf("crossed receipt admitted %+v %v", got, err)
			}
		})
	}
	for _, tc := range []struct {
		name   string
		change func(*NativeOwnerReceipt)
	}{
		{"unbound v1 diagnostic", func(x *NativeOwnerReceipt) { x.Kind = "darwin_owned_group_point_in_time_v1"; x.Binding = nil }},
		{"missing binding", func(x *NativeOwnerReceipt) { x.Binding = nil }},
		{"survivor", func(x *NativeOwnerReceipt) { x.LiveMembers = 1 }},
		{"scope overclaim", func(x *NativeOwnerReceipt) { x.NonGroup = "absent" }},
		{"uncertain status", func(x *NativeOwnerReceipt) { x.Trigger = "start_release_uncertain" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := exact
			tc.change(&r)
			if _, err := decodeNativeOwnerReceipt(encode(r), b, "fixture"); err == nil {
				t.Fatal("unqualified receipt admitted")
			}
		})
	}
	if _, err := decodeNativeOwnerReceipt(append(raw, '\n'), b, "fixture"); err == nil {
		t.Fatal("nonexact final layout admitted")
	}
}
