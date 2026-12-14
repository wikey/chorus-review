package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/wikey/chorus-review/internal/inference"
)

// runMCPSubmit serves the single MCP submission tool over stdio. The client
// spawns this subcommand per its launch profile's MCP configuration; the
// server validates with the single product validator and exclusively creates
// the submission record in the attempt evidence directory.
func runMCPSubmit(args []string, stdout, stderr io.Writer) int {
	config, err := inference.ParseMCPServerArgs(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	return inference.RunMCPServer(config, os.Stdin, stdout)
}
