package cli

import (
	"fmt"
	"os"
	"testing"

	"github.com/wikey/chorus-review/internal/inference"
)

// TestMain lets the test binary double as the product's mcp-submit server
// subcommand: attempt dispatch names os.Executable() as the server binary, so
// clients launched by CLI journeys re-exec this binary with "mcp-submit"
// argv, exactly like the installed product.
func TestMain(m *testing.M) {
	if handled, code := inference.RunAttemptOwnerPrivateMode(os.Args[1:]); handled {
		os.Exit(code)
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp-submit" {
		config, err := inference.ParseMCPServerArgs(os.Args[2:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		os.Exit(inference.RunMCPServer(config, os.Stdin, os.Stdout))
	}
	if os.Getenv("SPEC046_REPLAY_CAPTURE_DIR") != "" {
		fmt.Fprintln(os.Stderr, "T053 removed independent state capture; replay T058 fixtures on the accepted pre-deletion commit, not this build")
		os.Exit(2)
	}
	os.Exit(m.Run())
}
