package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// ForkResult has only a failure shape. A later specification will own any
// replacement success contract; this command cannot create or restore a run.
type ForkResult struct {
	SchemaVersion string `json:"schema_version"`
	Command       string `json:"command"`
	Outcome       string `json:"outcome"`
	Source        string `json:"source"`
	FailureCode   string `json:"failure_code"`
}

type storageRootFlag struct {
	value string
	set   bool
}

func (value *storageRootFlag) String() string { return value.value }
func (value *storageRootFlag) Set(input string) error {
	if value.set {
		return errors.New("fork storage root may be specified once")
	}
	value.value, value.set = input, true
	return nil
}

func runFork(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(stderr, "fork requires one source before flags")
		return 2
	}
	if hasSingleDashFlag(args[1:], "storage-root") {
		fmt.Fprintln(stderr, "fork requires --storage-root")
		return 2
	}
	flags := flag.NewFlagSet("fork", flag.ContinueOnError)
	flags.SetOutput(stderr)
	setFlagUsage(flags, stderr, "Usage: chorus-review fork SOURCE --storage-root CLEAN_ABSOLUTE")
	var destination storageRootFlag
	flags.Var(&destination, "storage-root", "clean absolute destination storage root")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return 2
	}
	if !destination.set || !filepath.IsAbs(destination.value) || filepath.Clean(destination.value) != destination.value {
		fmt.Fprintln(stderr, "fork requires one clean absolute --storage-root")
		return 2
	}
	if ctx.Err() != nil {
		fmt.Fprintln(stderr, "interrupted")
		return 130
	}
	source, err := filepath.Abs(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "fork source locator: %v\n", err)
		return 2
	}
	// Do not inspect or materialize the source or even create the destination.
	// A pre-foundation run must be opened by the build that created it.
	result := ForkResult{
		SchemaVersion: "chorus-review.command-result.v2",
		Command:       "fork",
		Outcome:       "failed",
		Source:        filepath.Clean(source),
		FailureCode:   "fork_restoration_deferred",
	}
	fmt.Fprintln(stderr, "fork restoration is deferred to the later Fork Restoration specification (issue #46); use the original build for an earlier-layout run")
	if err := json.NewEncoder(stdout).Encode(result); err != nil {
		fmt.Fprintf(stderr, "fork result: %v\n", err)
	}
	return 1
}
