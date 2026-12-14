package inference

import (
	"bytes"
	"slices"
	"strings"
)

// NativeCredentialChannel identifies a code-selected client credential
// transport. It is not a launch profile field or an assessment input value.
type NativeCredentialChannel uint8

const (
	NativeCredentialNone NativeCredentialChannel = iota
	NativeCredentialPiOpenAIKey
	NativeCredentialClaudeAnthropicKey
	NativeCredentialClaudeSubscription
	NativeCredentialPiSubscription
	NativeCredentialPiCompatibleKey
)

// ValidFor reports whether the named channel belongs to this client wiring.
func (c NativeCredentialChannel) ValidFor(wiring string) bool {
	return c.key(wiring) != "" || c == NativeCredentialPiSubscription && wiring == WiringPiExtension
}

func (c NativeCredentialChannel) key(wiring string) string {
	switch {
	case c == NativeCredentialPiOpenAIKey && wiring == WiringPiExtension:
		return "OPENAI_API_KEY"
	case c == NativeCredentialPiCompatibleKey && wiring == WiringPiExtension:
		return "CHORUS_PI_API_KEY"
	case c == NativeCredentialClaudeAnthropicKey && wiring == WiringMCPStdio:
		return "ANTHROPIC_API_KEY"
	case c == NativeCredentialClaudeSubscription && wiring == WiringMCPStdio:
		return "CLAUDE_CODE_OAUTH_TOKEN"
	default:
		return ""
	}
}

// nativeLaunchEnvironment is ephemeral dispatch data. Never persist it in
// attempt evidence. The credential is also held here to scrub literal echoes
// from captured output before ordinary redaction and result processing.
type nativeLaunchEnvironment struct {
	entries []string
	opaque  string
}

func prepareNativeCredential(base []string, channel NativeCredentialChannel, wiring string, lookup func(string) (string, bool)) (nativeLaunchEnvironment, bool) {
	var none nativeLaunchEnvironment
	if !validNativeRecipeEnvironment(base) {
		return none, false
	}
	if channel == NativeCredentialNone {
		return nativeLaunchEnvironment{entries: base}, true
	}
	name := channel.key(wiring)
	if !channel.ValidFor(wiring) || name != "" && lookup == nil {
		return none, false
	}
	for _, entry := range base {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "OPENAI_API_KEY", "CHORUS_PI_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN":
			return none, false
		}
	}
	if channel == NativeCredentialPiSubscription {
		// Pi reads its independently checked private OAuth slot. No
		// ambient credential input enters the owner environment.
		return nativeLaunchEnvironment{entries: base}, true
	}
	value, ok := lookup(name)
	if !ok || len(value) < 8 || len(value) > 4096 {
		return none, false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '!' || value[i] > '~' || value[i] == '"' || value[i] == '\\' {
			return none, false
		}
	}
	return nativeLaunchEnvironment{entries: append(slices.Clone(base), name+"="+value), opaque: value}, true
}

func redactNativeCredentialStream(data []byte, truncated bool, credential string) ([]byte, int) {
	if credential == "" || len(data) == 0 {
		return redactStream(data)
	}
	secret := []byte(credential)
	mask := []byte("<redacted:credential-v1>")
	count := bytes.Count(data, secret)
	if truncated {
		// Check after the last complete secret, so a suffix of that already
		// counted occurrence does not get counted as a separate clipped one.
		limit := len(data)
		if index := bytes.LastIndex(data, secret); index >= 0 {
			limit -= index + len(secret)
		}
		for size := min(limit, len(secret)-1); size > 0; size-- {
			if bytes.HasSuffix(data, secret[:size]) {
				data = append(slices.Clone(data[:len(data)-size]), mask...)
				count++
				break
			}
		}
	}
	data = bytes.ReplaceAll(data, secret, mask)
	redacted, ordinary := redactStream(data)
	return redacted, count + ordinary
}
