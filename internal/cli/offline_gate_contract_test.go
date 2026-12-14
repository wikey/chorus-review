package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineGateSelectsFakeclientBeforeFlags(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "scripts", "offline-gate.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `go test ./... ./internal/inference/testdata/fakeclient -count=1 "$@"`) {
		t.Fatal("testdata fixture must be in the original package list before test flags; later positional arguments are passed to test binaries")
	}
}

func TestOfflineGatePreservesCallerIdentity(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "scripts", "offline-gate.sh"))
	if err != nil {
		t.Fatal(err)
	}
	script := string(data)
	if strings.Contains(script, "--map-root-user") {
		t.Fatal("offline gate elevates permission-fault witnesses to namespace root")
	}
	for _, command := range []string{
		"unshare --net --map-current-user go test ./...",
		"CHORUS_REQUIRE_OPEN_TRACE=1 unshare --net --map-current-user go test ./internal/cli ./internal/run -run '^TestSC006'",
	} {
		if !strings.Contains(script, command) {
			t.Fatalf("offline gate lost caller-preserving whole-suite or SC006 command: %s", command)
		}
	}
}
