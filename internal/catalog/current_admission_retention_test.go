package catalog

import (
	"fmt"
	"strings"
	"testing"
)

func TestRetainedPromptPairEncodingIsInjective(t *testing.T) {
	left := EncodePromptPair(PromptRef{PromptID: "a@b", PromptVersion: "c"})
	right := EncodePromptPair(PromptRef{PromptID: "a", PromptVersion: "b@c"})
	if left != `["a@b","c"]` || right != `["a","b@c"]` || left == right {
		t.Fatalf("prompt pair encoding collided: %q %q", left, right)
	}
	if got, err := DecodePromptPair(left); err != nil || got != (PromptRef{PromptID: "a@b", PromptVersion: "c"}) {
		t.Fatalf("decoded pair = %#v, %v", got, err)
	}
	for name, encoded := range map[string]string{
		"separator":         "a@b@c",
		"malformed":         `["a",`,
		"wrong cardinality": `["a"]`,
		"non-string":        `["a",1]`,
		"non-canonical":     `[ "a", "b" ]`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodePromptPair(encoded); err == nil {
				t.Fatal("invalid prompt pair accepted")
			}
		})
	}
}

func TestCurrentV4CapacityTokenRefusals(t *testing.T) {
	for _, value := range []int{0, int(^uint(0) >> 1)} {
		body := strings.Replace(reviewOnlyProfileV3, "max_parallel_calls: 0", fmt.Sprintf("max_parallel_calls: %d", value), 1)
		if _, err := DecodeProfileCatalogV4([]byte(body), SemanticSourceUser); err != nil {
			t.Fatalf("valid capacity %d: %v", value, err)
		}
	}
	for name, token := range map[string]string{
		"negative": "-1", "fractional": "1.5", "quoted": "\"1\"", "explicit quoted int": "!!int \"1\"",
		"string": "unlimited", "null": "null", "overflow": "999999999999999999999999999999999999",
		"malformed": "[", "continued malformed": "\n        [", "distant malformed": "[\n        1,\n        2,",
		"duplicate": "1\n      max_parallel_calls: 2",
	} {
		t.Run(name, func(t *testing.T) {
			body := strings.Replace(reviewOnlyProfileV3, "max_parallel_calls: 0", "max_parallel_calls: "+token, 1)
			if _, err := DecodeProfileCatalogV4([]byte(body), SemanticSourceUser); err == nil {
				t.Fatal("invalid current capacity admitted")
			}
		})
	}
}
