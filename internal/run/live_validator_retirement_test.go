package run

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// T038a moves consumers before T038b removes the obsolete validator. The
// state.go implementation remains temporarily available until that deletion.
func TestObsoleteCapturedRequestAuthorityAbsent(t *testing.T) {
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate source")
	}
	root := filepath.Dir(here)
	if _, err := os.Lstat(filepath.Join(root, "request_authority.go")); !os.IsNotExist(err) {
		t.Fatalf("obsolete request-authority source remains: %v", err)
	}
	state, err := os.ReadFile(filepath.Join(root, "state.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, retired := range []string{"func ValidateCapturedConfigurationV6(", "func validateCapturedAttemptGenerations(", "func validateCapturedConfigurationDerivation("} {
		if strings.Contains(string(state), retired) {
			t.Errorf("obsolete retained-state authority remains: %s", retired)
		}
	}
}

func TestLiveConsumersDoNotUseCapturedStateValidator(t *testing.T) {
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate source")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(here), "..", ".."))
	cases := map[string][]string{
		"internal/run/run.go":          {"ValidateCapturedConfigurationV6("},
		"internal/run/recovery.go":     {"ValidateCapturedConfigurationV6(", "validateCapturedExecutorRequest("},
		"internal/run/deliberation.go": {"validateCapturedExecutorRequest("},
		"internal/archive/reader.go":   {"ValidateCapturedConfigurationV6("},
		"internal/cli/report.go":       {"ValidateCapturedConfigurationV6("},
	}
	for path, forbidden := range cases {
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		for _, call := range forbidden {
			if strings.Contains(string(data), call) {
				t.Errorf("%s still calls %s", path, call)
			}
		}
	}
}
