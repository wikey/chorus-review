package run

import (
	"fmt"
	"os"
	"os/exec"
	"testing"

	"github.com/wikey/chorus-review/internal/inference"
)

// TestMain lets the test binary double as the product's mcp-submit server
// subcommand: dispatchInferenceAttempt names os.Executable() as the server
// binary, so clients spawned by run journeys re-exec this binary with
// "mcp-submit" argv, exactly like the installed product.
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
		os.Exit(inference.RunMCPServer(config, os.Stdin, nativeReviewAcknowledgmentWriter(config, os.Stdout)))
	}
	if os.Getenv("SPEC046_REPLAY_CAPTURE_DIR") != "" {
		fmt.Fprintln(os.Stderr, "T053 removed independent state capture; replay T058 fixtures on the accepted pre-deletion commit, not this build")
		os.Exit(2)
	}
	runTestBuildAssets.root = os.TempDir()
	runTestBuildAssets.goTool, _ = exec.LookPath("go")
	runTestBuildAssets.compilerPATH = os.Getenv("PATH")
	runTestBuildAssets.compilerGOROOT = os.Getenv("GOROOT")
	status := m.Run()
	if err := removeRunTestBuildAssets(); err != nil {
		fmt.Fprintln(os.Stderr, "remove private test build assets:", err)
		if status == 0 {
			status = 1
		}
	}
	os.Exit(status)
}
