package catalog

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/wikey/chorus-review/internal/inference"
	"go.yaml.in/yaml/v3"
)

// Test056StrictLimitBaseline preserves the unmodified reader's treatment of
// missing and malformed fields rather than treating zero values as presence.
func Test056StrictLimitBaseline(t *testing.T) {
	raw, err := os.ReadFile("testdata/target-catalog-v4.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, before, after, want string }{
		{"missing grace", "      term_grace_ms: 10\n", "", ""},
		{"null grace", "term_grace_ms: 10", "term_grace_ms: null", ""},
		{"missing timeout", "      timeout_ms: 1000\n", "", "invalid limits"},
		{"null timeout", "timeout_ms: 1000", "timeout_ms: null", "invalid limits"},
		{"string", "timeout_ms: 1000", "timeout_ms: nope", "cannot unmarshal"},
		{"fraction accepted by existing YAML decoder", "timeout_ms: 1000", "timeout_ms: 1.5", ""},
		{"integer overflow", "timeout_ms: 1000", "timeout_ms: 9999999999999999999999999999999", "cannot unmarshal"},
		{"missing mapping", "    limits:\n      timeout_ms: 1000\n      term_grace_ms: 10\n      max_stdout_bytes: 4096\n      max_stderr_bytes: 4096\n", "", "invalid limits"},
		{"null mapping", "    limits:\n      timeout_ms: 1000\n      term_grace_ms: 10\n      max_stdout_bytes: 4096\n      max_stderr_bytes: 4096\n", "    limits: null\n", "invalid limits"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := strings.Replace(string(raw), tc.before, tc.after, 1)
			if input == string(raw) {
				t.Fatal("replacement not applied")
			}
			_, err := DecodeTargetCatalogV4ForSource([]byte(input), TargetCatalogSourceVerifiedFixture)
			if tc.want == "" && err != nil {
				t.Fatalf("baseline accepted input rejected: %v", err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
	mixed := strings.Replace(string(raw), "      term_grace_ms: 10\n", "", 1)
	mixed = strings.Replace(mixed, "timeout_ms: 1000", "timeout_ms: 3600001", 1)
	_, err = DecodeTargetCatalogV4ForSource([]byte(mixed), TargetCatalogSourceVerifiedFixture)
	var limitErr *inference.ClientLimitError
	if !errors.As(err, &limitErr) || limitErr.Field != "timeout_ms" {
		t.Fatalf("omission bypassed another supplied field: %v", err)
	}
}

func Test056CatalogLimitAdmission(t *testing.T) {
	raw, err := os.ReadFile("testdata/target-catalog-v4.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ old, replacement string }{
		{"timeout_ms: 1000", "timeout_ms: 3600001"},
		{"term_grace_ms: 10", "term_grace_ms: 30001"},
		{"max_stdout_bytes: 4096", "max_stdout_bytes: 16777217"},
		{"max_stderr_bytes: 4096", "max_stderr_bytes: 4194305"},
	} {
		t.Run(tc.replacement, func(t *testing.T) {
			input := strings.Replace(string(raw), tc.old, tc.replacement, 1)
			_, err := DecodeTargetCatalogV4ForSource([]byte(input), TargetCatalogSourceVerifiedFixture)
			var limitErr *inference.ClientLimitError
			if !errors.As(err, &limitErr) {
				t.Fatalf("expected range refusal: %v", err)
			}
		})
	}
	schema, err := jsonschema.NewCompiler().Compile(productPath(t, "schemas/target-catalog-v4.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ field, old, min, max, below, above string }{
		{"timeout", "timeout_ms: 1000", "timeout_ms: 1", "timeout_ms: 3600000", "timeout_ms: 0", "timeout_ms: 3600001"},
		{"grace", "term_grace_ms: 10", "term_grace_ms: 0", "term_grace_ms: 30000", "term_grace_ms: -1", "term_grace_ms: 30001"},
		{"stdout", "max_stdout_bytes: 4096", "max_stdout_bytes: 1", "max_stdout_bytes: 16777216", "max_stdout_bytes: 0", "max_stdout_bytes: 16777217"},
		{"stderr", "max_stderr_bytes: 4096", "max_stderr_bytes: 1", "max_stderr_bytes: 4194304", "max_stderr_bytes: 0", "max_stderr_bytes: 4194305"},
	} {
		for _, v := range []struct {
			text  string
			valid bool
		}{{tc.min, true}, {tc.max, true}, {tc.below, false}, {tc.above, false}} {
			for _, src := range []struct {
				name   string
				source TargetCatalogSource
				input  string
			}{
				{"fixture", TargetCatalogSourceVerifiedFixture, string(raw)},
				{"user", TargetCatalogSourceUser, strings.Replace(string(raw), "wiring_kind: in_process_fixture", "wiring_kind: mcp_stdio\n    client_executable_path: /bin/true", 1)},
			} {
				t.Run(tc.field+"/"+v.text+"/"+src.name, func(t *testing.T) {
					input := []byte(strings.Replace(src.input, tc.old, v.text, 1))
					var parsed any
					if err := yaml.Unmarshal(input, &parsed); err != nil {
						t.Fatal(err)
					}
					schemaErr := schema.Validate(normalizeYAML(parsed))
					decoded, decodeErr := DecodeTargetCatalogV4ForSource(input, src.source)
					if (schemaErr == nil) != v.valid || (decodeErr == nil) != v.valid {
						t.Fatalf("schema=%v decoder=%v", schemaErr, decodeErr)
					}
					if !v.valid {
						var limitErr *inference.ClientLimitError
						if !errors.As(decodeErr, &limitErr) {
							t.Fatalf("supplied range fault lost typed classification: %v", decodeErr)
						}
					}
					if v.valid {
						_, value, ok := strings.Cut(v.text, ": ")
						want, parseErr := strconv.Atoi(value)
						if !ok || parseErr != nil || len(decoded.Clients) != 1 {
							t.Fatalf("invalid fixture: %v", parseErr)
						}
						limits := decoded.Clients[0].Limits
						got := map[string]int{"timeout": limits.TimeoutMS, "grace": limits.TermGraceMS, "stdout": limits.MaxStdoutBytes, "stderr": limits.MaxStderrBytes}[tc.field]
						if got != want {
							t.Fatalf("admitted value changed: got %d want %d", got, want)
						}
					}
				})
			}
		}
	}
	maxInt := int(^uint(0) >> 1)
	for _, pair := range []struct{ old, key string }{
		{"timeout_ms: 1000", "timeout_ms"}, {"term_grace_ms: 10", "term_grace_ms"},
		{"max_stdout_bytes: 4096", "max_stdout_bytes"}, {"max_stderr_bytes: 4096", "max_stderr_bytes"},
	} {
		for _, value := range []int{-maxInt - 1, maxInt} {
			for _, src := range []struct {
				name   string
				source TargetCatalogSource
				input  string
			}{
				{"fixture", TargetCatalogSourceVerifiedFixture, string(raw)},
				{"user", TargetCatalogSourceUser, strings.Replace(string(raw), "wiring_kind: in_process_fixture", "wiring_kind: mcp_stdio\n    client_executable_path: /bin/true", 1)},
			} {
				input := strings.Replace(src.input, pair.old, pair.key+": "+strconv.Itoa(value), 1)
				_, err := DecodeTargetCatalogV4ForSource([]byte(input), src.source)
				var limitErr *inference.ClientLimitError
				if !errors.As(err, &limitErr) || limitErr.Field != pair.key {
					t.Fatalf("native extreme for %s/%s: %v", src.name, pair.key, err)
				}
			}
		}
	}
	// The baseline's float-to-int decode can overflow to MinInt. Such input
	// retains its generic structural classification rather than a new range
	// diagnostic, regardless of source class or which field carries it.
	for _, pair := range []struct{ old, key string }{
		{"timeout_ms: 1000", "timeout_ms"}, {"term_grace_ms: 10", "term_grace_ms"},
		{"max_stdout_bytes: 4096", "max_stdout_bytes"}, {"max_stderr_bytes: 4096", "max_stderr_bytes"},
	} {
		for _, token := range []string{"-99999999999999999999", "-9223372036854775809", "9223372036854775808.0"} {
			for _, src := range []struct {
				name   string
				source TargetCatalogSource
				input  string
			}{
				{"fixture", TargetCatalogSourceVerifiedFixture, string(raw)},
				{"user", TargetCatalogSourceUser, strings.Replace(string(raw), "wiring_kind: in_process_fixture", "wiring_kind: mcp_stdio\n    client_executable_path: /bin/true", 1)},
			} {
				t.Run("unrepresentable/"+src.name+"/"+pair.key+"/"+token, func(t *testing.T) {
					input := strings.Replace(src.input, pair.old, pair.key+": "+token, 1)
					_, err := DecodeTargetCatalogV4ForSource([]byte(input), src.source)
					var limitErr *inference.ClientLimitError
					if err == nil || errors.As(err, &limitErr) || !strings.Contains(err.Error(), "invalid limits") {
						t.Fatalf("baseline classification changed: %v", err)
					}
				})
			}
		}
	}
	if strconv.IntSize == 64 {
		input := strings.Replace(string(raw), "timeout_ms: 1000", "timeout_ms: -9223372036854775808.0", 1)
		_, err := DecodeTargetCatalogV4ForSource([]byte(input), TargetCatalogSourceVerifiedFixture)
		var limitErr *inference.ClientLimitError
		if !errors.As(err, &limitErr) || limitErr.Field != "timeout_ms" {
			t.Fatalf("representable native minimum lost its range classification: %v", err)
		}
	}
	// Simulate a platform that saturates an overflowing conversion to a
	// positive native maximum. The generic refusal must not depend on the
	// converted value being negative on the current platform.
	overflow := []byte(strings.Replace(string(raw), "timeout_ms: 1000", "timeout_ms: 9223372036854775808.0", 1))
	var saturated TargetCatalog
	node, err := decodeStrictYAMLWithNode(overflow, &saturated)
	if err != nil {
		t.Fatal(err)
	}
	saturated.Clients[0].Limits.TimeoutMS = maxInt
	err = admitCatalogClientLimits(node, saturated.Clients)
	var saturationLimitErr *inference.ClientLimitError
	if err == nil || errors.As(err, &saturationLimitErr) || !strings.Contains(err.Error(), "invalid limits") {
		t.Fatalf("saturation was not refused generically: %v", err)
	}
	user := strings.Replace(string(controlledCatalogV4("/bin/true")), "timeout_ms: 1000", "timeout_ms: 3600001", 1)
	_, err = DecodeTargetCatalogV4ForSource([]byte(user), TargetCatalogSourceUser)
	var limitErr *inference.ClientLimitError
	if !errors.As(err, &limitErr) || limitErr.Field != "timeout_ms" {
		t.Fatalf("user range refusal: %v", err)
	}
}

func Test056PackagedLimitCorpus(t *testing.T) {
	for _, tc := range []struct {
		path   string
		source TargetCatalogSource
	}{
		{"../../config/examples/production-target-catalog.yaml", TargetCatalogSourceUser},
		{"../../packaging/assets/target-catalog.yaml", TargetCatalogSourceUser},
		{"../../packaging/assets/fixture-target-catalog.yaml", TargetCatalogSourceVerifiedFixture},
		{"testdata/target-catalog-v4.yaml", TargetCatalogSourceVerifiedFixture},
	} {
		t.Run(tc.path, func(t *testing.T) {
			raw, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = DecodeTargetCatalogV4ForSource(raw, tc.source); err != nil {
				t.Fatal(err)
			}
		})
	}
	seed, err := os.ReadFile("../../packaging/assets/user-config-seed/target-catalog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := DecodeTargetCatalogV4ForSource(seed, TargetCatalogSourceUser)
	if !errors.Is(err, ErrUnconfiguredTargetCatalog) || len(catalog.Clients) != 0 {
		t.Fatalf("seed is not the empty unconfigured catalog: %v", err)
	}
}
