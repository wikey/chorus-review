package inference

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestNativeCredentialChannel057(t *testing.T) {
	const dummy = "fixture-opaque-value-057"
	for _, tc := range []struct {
		channel NativeCredentialChannel
		wiring  string
		name    string
	}{
		{NativeCredentialPiOpenAIKey, WiringPiExtension, "OPENAI_API_KEY"},
		{NativeCredentialPiCompatibleKey, WiringPiExtension, "CHORUS_PI_API_KEY"},
		{NativeCredentialClaudeAnthropicKey, WiringMCPStdio, "ANTHROPIC_API_KEY"},
		{NativeCredentialClaudeSubscription, WiringMCPStdio, "CLAUDE_CODE_OAUTH_TOKEN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := []string{"LC_ALL=C", "HOME=/private/fixture"}
			lookups := 0
			lookup := func(key string) (string, bool) {
				lookups++
				if key != tc.name {
					t.Fatal("looked up an undeclared credential name")
				}
				return dummy, true
			}
			got, ready := prepareNativeCredential(base, tc.channel, tc.wiring, lookup)
			if !ready || lookups != 1 || !slices.Equal(got.entries, []string{base[0], base[1], tc.name + "=" + dummy}) || got.opaque != dummy || len(base) != 2 {
				t.Fatal("named credential did not stay confined to the ephemeral launch environment")
			}
			for _, base := range [][]string{{"OPENAI_API_KEY=fixture"}, {"CHORUS_PI_API_KEY=fixture"}, {"ANTHROPIC_API_KEY=fixture"}, {"ANTHROPIC_AUTH_TOKEN=fixture"}, {"CLAUDE_CODE_OAUTH_TOKEN=fixture"}, nil} {
				if _, ok := prepareNativeCredential(base, tc.channel, tc.wiring, lookup); ok || lookups != 1 {
					t.Fatal("conflicting selected environment reached credential lookup")
				}
			}
			if _, ok := prepareNativeCredential(base, tc.channel, WiringInProcessFixture, lookup); ok || lookups != 1 {
				t.Fatal("different wiring reached credential lookup")
			}
			for _, tc2 := range []struct {
				value   string
				present bool
			}{{dummy, false}, {"", true}, {"fixture\nline", true}, {strings.Repeat("a", 4097), true}} {
				if got, ok := prepareNativeCredential(base, tc.channel, tc.wiring, func(string) (string, bool) { return tc2.value, tc2.present }); ok || got.entries != nil || got.opaque != "" {
					t.Fatal("invalid credential produced launch data")
				}
			}
			if got, ok := prepareNativeCredential(base, NativeCredentialNone, tc.wiring, lookup); !ok || lookups != 1 || got.opaque != "" || !slices.Equal(got.entries, base) {
				t.Fatal("ordinary controlled environment acquired credential authority")
			}
		})
	}
}

func TestNativePiSubscriptionDoesNotResolveEnvironment057(t *testing.T) {
	base := []string{"LC_ALL=C", "PI_CODING_AGENT_DIR=/private/fixture"}
	lookup := func(string) (string, bool) {
		t.Fatal("Pi subscription consulted the parent environment for a credential")
		return "", false
	}
	got, ok := prepareNativeCredential(base, NativeCredentialPiSubscription, WiringPiExtension, lookup)
	if !ok || got.opaque != "" || !slices.Equal(base, got.entries) {
		t.Fatal("Pi subscription did not keep the bounded launch environment")
	}
	if _, ok := prepareNativeCredential(base, NativeCredentialPiSubscription, WiringMCPStdio, lookup); ok {
		t.Fatal("Pi subscription credential source crossed wiring")
	}
}

func TestNativeCredentialStreamRedaction057(t *testing.T) {
	const mask = "<redacted:credential-v1>"
	const dummy = "opaque-fixture-057"
	for _, tc := range []struct {
		wire, want string
		trunc      bool
		count      int
	}{
		{"prefix " + dummy + " suffix " + dummy, "prefix " + mask + " suffix " + mask, false, 2},
		{"echo=" + dummy + " again=" + dummy[:7], "echo=" + mask + " again=" + mask, true, 2},
		{"echo=" + dummy[:7], "echo=" + dummy[:7], false, 0},
		{"echo=" + dummy, "echo=" + mask, true, 1},
	} {
		data := []byte(tc.wire)
		got, n := redactNativeCredentialStream(data, tc.trunc, dummy)
		if string(got) != tc.want || n != tc.count || !bytes.Equal(data, []byte(tc.wire)) {
			t.Fatal("redaction did not preserve the bounded stream and count as expected")
		}
	}
}
