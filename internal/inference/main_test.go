package inference

import (
	"fmt"
	"os"
	"testing"
)

// TestMain lets the test binary serve as the real mcp-submit server when a
// shim journey spawns it from a rendered chorus-mcp-config.json — the same
// dispatch the run package uses, so the shim tests exercise the exact
// production transport shape with no environment coordinates.
func TestMain(m *testing.M) {
	if handled, code := RunAttemptOwnerPrivateMode(os.Args[1:]); handled {
		os.Exit(code)
	}
	if code := runAttemptOwnerTestHelper(); code >= 0 {
		os.Exit(code)
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp-submit" {
		config, err := ParseMCPServerArgs(os.Args[2:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		os.Exit(RunMCPServer(config, os.Stdin, os.Stdout))
	}
	os.Exit(m.Run())
}
