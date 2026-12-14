package inference

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

const nativeOwnerScopedReceiptV2 = "darwin_owned_group_point_in_time_v2"
const nativeOwnerReceiptBytes = 4096

// NativeOwnerBinding names the exact durable execution entry supplied by the
// caller. It contains neither a PID nor live signaling or dispatch authority.
type NativeOwnerBinding struct {
	RunID            string `json:"run_id"`
	AssignmentRef    string `json:"assignment_ref"`
	AssignmentLength int64  `json:"assignment_length"`
	AttemptID        string `json:"attempt_id"`
	AttemptNonce     string `json:"attempt_nonce"`
	EntrySequence    int    `json:"entry_sequence"`
	EntrySHA256      string `json:"entry_sha256"`
	RecipeID         string `json:"recipe_id"`
}

func (b NativeOwnerBinding) Valid() bool {
	label := func(s string) bool {
		if s == "" || len(s) > 512 {
			return false
		}
		for _, r := range s {
			if r < 0x21 || r > 0x7e {
				return false
			}
		}
		return true
	}
	lowerHex := func(s string, digits int) bool {
		if len(s) != digits || strings.ToLower(s) != s {
			return false
		}
		_, err := hex.DecodeString(s)
		return err == nil
	}
	assignment, kind := strings.CutPrefix(b.AssignmentRef, "sha256:")
	return label(b.RunID) && label(b.AttemptID) && kind && lowerHex(assignment, 64) && b.AssignmentLength >= 0 &&
		lowerHex(b.AttemptNonce, 32) && b.EntrySequence > 0 && lowerHex(b.EntrySHA256, 64) &&
		(LaunchAssessment{RecipeID: b.RecipeID, Support: LaunchSupportScoped}).Valid()
}

// NativeOwnerReceipt describes one bounded point-in-time sample of the owned
// group. It is not full cleanup and does not authorize a subsequent start.
// A v1 shape may be produced for T007 controlled diagnostics only.
type NativeOwnerReceipt struct {
	Kind        string              `json:"kind"`
	AttemptID   string              `json:"attempt_id"`
	ClientRef   string              `json:"client_ref"`
	Trigger     string              `json:"trigger"`
	LiveMembers int                 `json:"live_members"`
	NonGroup    string              `json:"non_group"`
	SampleNS    int64               `json:"sample_ns"`
	Binding     *NativeOwnerBinding `json:"binding,omitempty"`
}

func decodeNativeOwnerReceipt(raw []byte, expected NativeOwnerBinding, client string) (NativeOwnerReceipt, error) {
	var none NativeOwnerReceipt
	if !expected.Valid() || client == "" || len(raw) > nativeOwnerReceiptBytes {
		return none, errors.New("missing or invalid native receipt authority")
	}
	var r NativeOwnerReceipt
	if err := json.Unmarshal(raw, &r); err != nil {
		return none, errors.New("native owner receipt is unreadable")
	}
	canonical, err := json.Marshal(r)
	if err != nil || !bytes.Equal(raw, canonical) {
		return none, errors.New("native owner receipt is not one exact final object")
	}
	if r.Kind != nativeOwnerScopedReceiptV2 || r.Binding == nil || *r.Binding != expected || r.AttemptID != expected.AttemptNonce || r.ClientRef != client {
		return none, errors.New("native owner receipt differs from admitted attempt entry")
	}
	if r.LiveMembers != 0 || r.NonGroup != "unknown" || r.SampleNS <= 0 {
		return none, errors.New("native owner receipt lacks an established scoped sample")
	}
	switch r.Trigger {
	case "selected_exit", "execution_deadline", "controller_eof":
	default:
		return none, errors.New("native owner receipt retains material control uncertainty")
	}
	return r, nil
}
