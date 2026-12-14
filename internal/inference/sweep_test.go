package inference

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repoWalk visits non-test product sources under the named repo-relative
// roots, calling visit with the repo-relative path and file bytes.
func repoWalk(t *testing.T, roots []string, extensions []string, visit func(path string, data []byte)) {
	t.Helper()
	for _, root := range roots {
		err := filepath.Walk(filepath.Join("..", "..", root), func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return err
			}
			keep := false
			for _, extension := range extensions {
				if strings.HasSuffix(path, extension) {
					keep = true
				}
			}
			if !keep || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			rel, _ := filepath.Rel(filepath.Join("..", ".."), path)
			visit(rel, data)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// SC-002: exactly one submission-admission implementation. The JSON Schema
// engine is imported by internal/responsecontract alone; no second admission
// engine enters the module graph; the retired wire schemas are gone.
func TestSingleAdmissionAuthority(t *testing.T) {
	repoWalk(t, []string{"internal", "cmd"}, []string{".go"}, func(path string, data []byte) {
		if strings.Contains(string(data), "santhosh-tekuri/jsonschema") && !strings.HasPrefix(path, filepath.Join("internal", "responsecontract")) {
			t.Fatalf("second admission engine import in %s", path)
		}
		if strings.Contains(string(data), "google/jsonschema-go") {
			t.Fatalf("rejected admission engine import in %s", path)
		}
	})
	module, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(module), "google/jsonschema-go") {
		t.Fatal("rejected admission engine in module graph")
	}
	for _, retired := range []string{
		"host-adapter-command-v1.schema.json", "host-adapter-result-v1.schema.json",
		"pi-rpc-bridge-config-v1.schema.json", "pi-rpc-failure-v1.schema.json",
		"pi-rpc-payload-observation-v1.schema.json", "pi-rpc-ready-v1.schema.json",
		"pi-event-stream-v1.schema.json", "wrapper-observation-v1.schema.json",
		"claude-cli-wrapper-v1.schema.json", "fixture-wrapper-v1.schema.json",
		"fixture-wrapper-v2.schema.json",
	} {
		if _, err := os.Stat(filepath.Join("..", "..", "schemas", retired)); !os.IsNotExist(err) {
			t.Fatalf("retired wire schema present: %s", retired)
		}
	}
	for _, retired := range []string{"internal/executor", "executors/claude-print", "executors/pi-rpc", "executors/host-common"} {
		if _, err := os.Stat(filepath.Join("..", "..", retired)); !os.IsNotExist(err) {
			t.Fatalf("retired member present: %s", retired)
		}
	}
}

// SC-007: successor configuration, commands, reports, and documentation carry
// inference-client vocabulary only. No whitelist entries are needed: nothing
// in the swept surfaces may mention the retired contract.
func TestRetiredVocabularyAbsentFromProductSurfaces(t *testing.T) {
	forbidden := []string{
		"host_adapter", "host-adapter", "HostAdapter",
		"adapter_runtime", "AdapterRuntime", "adapter.mjs",
		"probe-host", "probe_host", "probeHost",
		"wrapper-observation", "wrapper_observation_schema",
		"pi-rpc", "claude-print", "host-common",
		"host_family", "HostFamily", "host_ref:", "HostRef",
		"executor_ref", "ExecutorRef",
		"compatibility_profile", "CompatibilityProfile",
		"external_host", "external-host", "ExternalHost",
		"provider_unavailable", "provider_fallback_tolerance",
		"TerminalUnavailable", "terminal_unavailable",
		"CHORUS_MCP_SERVER_ARGV", "CHORUS_ATTEMPT_EVIDENCE_DIR",
	}
	repoWalk(t, []string{"internal", "cmd", "config", "packaging", "schemas", "executors", "docs", "README.md"}, []string{".go", ".yaml", ".json", ".mjs", ".md"}, func(path string, data []byte) {
		text := string(data)
		for _, token := range forbidden {
			if strings.Contains(text, token) {
				t.Fatalf("retired vocabulary %q in %s", token, path)
			}
		}
	})
}

func TestCurrentLaunchHasNoLiveImageSamplingOrVersionProbe(t *testing.T) {
	repoWalk(t, []string{"internal/inference"}, []string{".go"}, func(path string, data []byte) {
		text := string(data)
		for _, forbidden := range []string{"observeRunningIdentity", "/proc/%d/exe", `"--version"`} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("current inference source contains retired sampling/probe %q in %s", forbidden, path)
			}
		}
	})
	for _, retiredSource := range []string{"running_identity_linux.go", "running_identity_other.go"} {
		if _, err := os.Stat(retiredSource); !os.IsNotExist(err) {
			t.Fatalf("retired live-image implementation remains: %s", retiredSource)
		}
	}
	for _, schemaName := range []string{"../../schemas/inference-process-v2.schema.json", "../../schemas/inference-observation-v2.schema.json"} {
		data, err := os.ReadFile(schemaName)
		if err != nil {
			t.Fatal(err)
		}
		for _, retired := range []string{"running_identity", "version_self_description", "client_version"} {
			if strings.Contains(string(data), retired) {
				t.Fatalf("current schema %s contains %q", schemaName, retired)
			}
		}
	}
}

// SC-006: elapsed_ms is evidence only. Its declarations, projection and
// controller-clock assignments cannot be used by scheduling or gate code.
func TestElapsedMSHasNoConsumers(t *testing.T) {
	holders := []string{}
	repoWalk(t, []string{"internal", "cmd", "executors"}, []string{".go", ".mjs"}, func(path string, data []byte) {
		text := string(data)
		if strings.Contains(text, "ElapsedMS") || strings.Contains(text, "elapsed_ms") {
			holders = append(holders, path)
			occurrences := strings.Count(text, "ElapsedMS") + strings.Count(text, "elapsed_ms")
			switch {
			case strings.HasSuffix(path, filepath.Join("inference", "launch.go")):
				if occurrences != 7 {
					t.Fatalf("elapsed_ms occurrence count in %s = %d (declarations, wire tags, projection and legacy assignment only); a new read may be a consumer", path, occurrences)
				}
			case strings.HasSuffix(path, filepath.Join("inference", "attempt_owner_launch_linux.go")),
				strings.HasSuffix(path, filepath.Join("inference", "attempt_owner_controller_darwin.go")):
				if occurrences != 1 {
					t.Fatalf("elapsed_ms occurrence count in %s = %d (one owner assignment expected); a new read may be a consumer", path, occurrences)
				}
			default:
				t.Fatalf("elapsed_ms appeared on an unlisted source surface: %s", path)
			}
		}
	})
	if len(holders) != 3 || !strings.HasSuffix(holders[0], filepath.Join("inference", "attempt_owner_controller_darwin.go")) || !strings.HasSuffix(holders[1], filepath.Join("inference", "attempt_owner_launch_linux.go")) || !strings.HasSuffix(holders[2], filepath.Join("inference", "launch.go")) {
		t.Fatalf("elapsed_ms source/assignment inventory changed: %v", holders)
	}
}
