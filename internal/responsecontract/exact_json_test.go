package responsecontract

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestExactJSONUniqueMembers(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		duplicate  bool
	}{
		{"root", `{"a":1,"a":2}`, true},
		{"nested", `{"b":{"a":1,"a":2}}`, true},
		{"array", `[{"a":1,"a":2}]`, true},
		{"escape", `{"a":1,"\u0061":2}`, true},
		{"surrogate", `{"\ud800":1,"\ufffd":2}`, true},
		{"tolerant UTF8", "{\"\xff\":1,\"\\ufffd\":2}", true},
		{"siblings", `[{"a":1},{"a":2}]`, false},
		{"parent and child", `{"a":{"a":1},"b":[1,{"a":2}]}`, false},
		{"name equals value", `{"a":"a","b":"a"}`, false},
		{"large number", `{"a":1e99999999,"a":0}`, true},
		{"truncation", `{"a":1,"a":2`, false},
		{"malformed escape", `{"a":1,"a":"\x"}`, false},
		{"trailing comma", `{"a":1,"a":2,}`, false},
		{"second value", `{"a":1,"a":2} {}`, false},
		{"trailing junk", `{"a":1,"a":2} !`, false},
		{"whitespace", " \r\n{\"a\":1,\"a\":2}\t\r\n", true},
		{"scalar", `"a"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(tc.body)
			copyBefore := bytes.Clone(body)
			err := CheckExactResponseJSON(body)
			if (err != nil) != tc.duplicate || err != nil && !errors.Is(err, ErrDuplicateResponseMember) {
				t.Fatalf("duplicate=%v, got %v", tc.duplicate, err)
			}
			if !bytes.Equal(body, copyBefore) {
				t.Fatal("input bytes changed")
			}
		})
	}
	for _, depth := range []int{10_000, 10_001} {
		body := []byte(`{"a":1,"a":` + strings.Repeat("[", depth-1) + "0" + strings.Repeat("]", depth-1) + "}")
		allowed := depth == 10_000
		if json.Valid(body) != allowed || errors.Is(CheckExactResponseJSON(body), ErrDuplicateResponseMember) != allowed {
			t.Fatalf("depth %d disagrees with pinned full-value decoding", depth)
		}
	}
}
