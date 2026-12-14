package catalog

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

func Test056AllCatalogLimitDiagnostics(t *testing.T) {
	raw, err := os.ReadFile("testdata/target-catalog-v4.yaml")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(string(raw), "aliases:\n", 2)
	if len(parts) != 2 {
		t.Fatal("fixture missing aliases")
	}
	client := strings.TrimPrefix(parts[0], "catalog_version: 4\nclients:\n")
	first := strings.NewReplacer("timeout_ms: 1000", "timeout_ms: 0", "term_grace_ms: 10", "term_grace_ms: -1", "max_stdout_bytes: 4096", "max_stdout_bytes: 16777217", "max_stderr_bytes: 4096", "max_stderr_bytes: 4194305").Replace(client)
	second := strings.NewReplacer("fixture-v2", "sensitive-client-canary", "timeout_ms: 1000", "timeout_ms: 3600001").Replace(client)
	if !strings.Contains(second, "sensitive-client-canary") {
		t.Fatal("canary not installed")
	}
	want := strings.Join([]string{
		"client entry 1: timeout_ms is 0; supported range is 1–3600000 ms",
		"client entry 1: term_grace_ms is -1; supported range is 0–30000 ms",
		"client entry 1: max_stdout_bytes is 16777217; supported range is 1–16777216 bytes",
		"client entry 1: max_stderr_bytes is 4194305; supported range is 1–4194304 bytes",
		"client entry 2: timeout_ms is 3600001; supported range is 1–3600000 ms",
	}, " | ")
	for _, source := range []TargetCatalogSource{TargetCatalogSourceUser, TargetCatalogSourceVerifiedFixture} {
		for _, mixed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%v/mixed=%t", source, mixed), func(t *testing.T) {
				last := second
				expected := want
				if mixed {
					last = strings.Replace(last, "term_grace_ms: 10", "term_grace_ms: -99999999999999999999", 1)
					expected += " | other numeric limits could not be represented"
				}
				input := "catalog_version: 4\nclients:\n" + first + last + "aliases:\n" + parts[1]
				if source == TargetCatalogSourceUser {
					input = strings.ReplaceAll(input, "wiring_kind: in_process_fixture", "wiring_kind: mcp_stdio\n    client_executable_path: /bin/true")
				}
				_, err := DecodeTargetCatalogV4ForSource([]byte(input), source)
				if err == nil || err.Error() != expected {
					t.Fatalf("got %v, want %q", err, expected)
				}
				if strings.Contains(err.Error(), "sensitive-client-canary") || strings.Contains(err.Error(), "-99999999999999999999") {
					t.Fatalf("raw input leaked: %v", err)
				}
			})
		}
	}
}

func Test056ActionableCatalogLimitDiagnostic(t *testing.T) {
	raw, err := os.ReadFile("testdata/target-catalog-v4.yaml")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(string(raw), "aliases:\n", 2)
	if len(parts) != 2 {
		t.Fatal("fixture missing aliases")
	}
	client := strings.TrimPrefix(parts[0], "catalog_version: 4\nclients:\n")
	for _, source := range []TargetCatalogSource{TargetCatalogSourceUser, TargetCatalogSourceVerifiedFixture} {
		for _, tc := range []struct{ name, first, second, want string }{
			{"unused second", "1000", "3600001", "client entry 2: timeout_ms is 3600001; supported range is 1–3600000 ms"},
			{"first before second", "0", "3600001", "client entry 1: timeout_ms is 0; supported range is 1–3600000 ms | client entry 2: timeout_ms is 3600001; supported range is 1–3600000 ms"},
			{"negative", "1000", "-2", "client entry 2: timeout_ms is -2; supported range is 1–3600000 ms"},
			{"native maximum", "1000", strconv.Itoa(int(^uint(0) >> 1)), fmt.Sprintf("client entry 2: timeout_ms is %d; supported range is 1–3600000 ms", int(^uint(0)>>1))},
			{"decoded float", "1000", "3600001.75", "client entry 2: timeout_ms is 3600001; supported range is 1–3600000 ms"},
		} {
			t.Run(fmt.Sprintf("%v/%s", source, tc.name), func(t *testing.T) {
				first := strings.Replace(client, "timeout_ms: 1000", "timeout_ms: "+tc.first, 1)
				second := strings.Replace(client, "timeout_ms: 1000", "timeout_ms: "+tc.second, 1)
				second = strings.Replace(second, "fixture-v2", "sensitive-client-canary", 1)
				input := "catalog_version: 4\nclients:\n" + first + second + "aliases:\n" + parts[1]
				if source == TargetCatalogSourceUser {
					input = strings.ReplaceAll(input, "wiring_kind: in_process_fixture", "wiring_kind: mcp_stdio\n    client_executable_path: /bin/true")
				}
				_, err := DecodeTargetCatalogV4ForSource([]byte(input), source)
				if err == nil || err.Error() != tc.want {
					t.Fatalf("got %v, want %q", err, tc.want)
				}
				if strings.Contains(err.Error(), "sensitive-client-canary") || strings.Contains(err.Error(), "3600001.75") {
					t.Fatalf("raw input leaked: %v", err)
				}
			})
		}
	}
}
