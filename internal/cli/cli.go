package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/wikey/chorus-review/internal/buildinfo"
	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/progress"
	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// Run dispatches one public command, writes only through the supplied streams,
// and returns the process exit code without terminating the host process.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return (Handler{}).Run(ctx, args, stdout, stderr)
}

// RunProcess is the physical CLI entry. Only this entry can qualify the
// inherited stderr descriptor, and only after attached argument validation.
func RunProcess(ctx context.Context, args []string) int {
	h := Handler{openProgress: func() progress.Sink { return openAttachedProgress(2) }}
	return h.Run(ctx, args, os.Stdout, os.Stderr)
}

type Handler struct {
	Service        runpkg.Service
	ExecutablePath func() (string, error)
	openProgress   func() progress.Sink
}

func (h Handler) attachProgress(ctx context.Context, quiet bool) (context.Context, *progress.Session) {
	if quiet {
		return runpkg.WithAttachedProgress(ctx, nil), nil
	}
	if h.openProgress != nil {
		if display := progress.New(h.openProgress()); display != nil {
			return runpkg.WithAttachedProgress(ctx, display), display
		}
	}
	return ctx, nil
}

func (h Handler) Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		writeHelp(stdout, "")
		return 0
	}
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintln(stdout, buildinfo.Current().Render())
		return 0
	}
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") && supportedCommand(args[0]) {
		writeHelp(stdout, args[0])
		return 0
	}
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: chorus-review <sing|listen|cue|fork|archive|verify-bundle|mcp-submit> ...")
		return 2
	}
	switch args[0] {
	case "sing":
		return h.runSing(ctx, args[1:], stdout, stderr)
	case "listen":
		return runListen(args[1:], stdout, stderr)
	case "cue":
		return h.runCue(ctx, args[1:], stdout, stderr)
	case "fork":
		return runFork(ctx, args[1:], stdout, stderr)
	case "archive":
		return runArchive(ctx, args[1:], stdout, stderr)
	case "verify-bundle":
		return runVerifyBundle(args[1:], stdout, stderr)
	case "mcp-submit":
		return runMCPSubmit(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		return 2
	}
}
func supportedCommand(command string) bool {
	switch command {
	case "sing", "listen", "cue", "fork", "archive", "verify-bundle", "mcp-submit":
		return true
	}
	return false
}
func writeHelp(out io.Writer, command string) {
	if command == "" {
		fmt.Fprint(out, `Chorus Review

Usage: chorus-review <command> [options]

Commands: sing, listen, cue, fork, archive, verify-bundle, mcp-submit

Initial review:
  chorus-review sing --profile ID --focus ID --review-bundle CLEAN_ABSOLUTE [--catalog fixture] [--quiet]

Initial sing discovers chorus-review/config.yaml beneath the user configuration directory and uses its storage_root. The Review Bundle supplies presented review sources and does not select storage. --catalog fixture uses verified fixture targets while retaining the selected profile and focus identities.

The physical executable discovers the verified bundle. Only verify-bundle accepts an explicit bundle root.

Ordinary target catalogs can launch operator-configured runtimes. Those runtimes may read credentials, contact providers, and incur charges. Provider runtimes, model catalogs, and credentials remain operator custody.
`)
		return
	}
	switch command {
	case "sing":
		fmt.Fprint(out, singUsage+`

Initial sing discovers chorus-review/config.yaml beneath the user configuration directory and uses its storage_root. The Review Bundle supplies presented review sources and does not select storage. --catalog fixture uses verified fixture targets while retaining the selected profile and focus identities.

The physical executable discovers the verified bundle. Only verify-bundle accepts an explicit bundle root.

Ordinary target catalogs can launch operator-configured runtimes. Those runtimes may read credentials, contact providers, and incur charges. Provider runtimes, model catalogs, and credentials remain operator custody.
`)
	case "listen":
		fmt.Fprint(out, "Usage: chorus-review listen [--format human|json] RUN-OR-ARCHIVE\n")
	case "cue":
		fmt.Fprintln(out, cueUsage)
	case "fork":
		fmt.Fprint(out, "Usage: chorus-review fork SOURCE --storage-root CLEAN_ABSOLUTE\n")
	case "archive":
		fmt.Fprint(out, "Usage: chorus-review archive RUN --output FILE.chorus\n")
	case "verify-bundle":
		fmt.Fprint(out, "Usage: chorus-review verify-bundle [--bundle-root ABSOLUTE]\n\nVerification is read-only. An omitted root uses the physical executable bundle.\n")
	case "mcp-submit":
		fmt.Fprint(out, "Usage: chorus-review mcp-submit EVIDENCE_DIR NONCE SCHEMA_SHA256 LIFETIME_MS\n\nServes one MCP submission tool over standard input and output for one attempt. The inference client starts it according to the selected launch profile.\n")
	}
}
func runVerifyBundle(args []string, stdout, stderr io.Writer) int {
	if hasSingleDashFlag(args, "bundle-root") {
		fmt.Fprintln(stderr, "verify-bundle requires --bundle-root")
		return 2
	}
	flags := flag.NewFlagSet("verify-bundle", flag.ContinueOnError)
	flags.SetOutput(stderr)
	setFlagUsage(flags, stderr, "Usage: chorus-review verify-bundle [--bundle-root ABSOLUTE]")
	var root exactStringFlag
	flags.Var(&root, "bundle-root", "absolute bundle root (defaults to the physical executable root)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || root.count > 1 || root.count == 1 && root.value == "" {
		fmt.Fprintln(stderr, "verify-bundle accepts at most one --bundle-root")
		return 2
	}
	if root.count == 0 {
		executable, err := os.Executable()
		if err != nil {
			fmt.Fprintf(stderr, "bundle_root_discovery_failed: %v\n", err)
			return 1
		}
		discovered, _, err := bundle.DiscoverBundleRoot(executable)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		root.value = discovered
	} else if !filepath.IsAbs(root.value) || filepath.Clean(root.value) != root.value {
		fmt.Fprintln(stderr, "verify-bundle --bundle-root must be clean and absolute")
		return 2
	}
	result, err := bundle.VerifyRoot(root.value)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err = json.NewEncoder(stdout).Encode(result); err != nil {
		fmt.Fprintf(stderr, "verify-bundle result: %v\n", err)
		return 1
	}
	return 0
}

type exactStringFlag struct {
	value string
	count int
}

func (value *exactStringFlag) String() string { return value.value }
func (value *exactStringFlag) Set(input string) error {
	value.value = input
	value.count++
	return nil
}

func setFlagUsage(flags *flag.FlagSet, out io.Writer, usage string) {
	flags.Usage = func() { fmt.Fprintln(out, usage) }
}

func hasSingleDashFlag(args []string, names ...string) bool {
	accepted := make(map[string]bool, len(names))
	for _, name := range names {
		accepted[name] = true
	}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if arg == "--" {
			break
		}
		if strings.HasPrefix(arg, "--") {
			name, _, hasValue := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
			if accepted[name] && !hasValue {
				index++
			}
			continue
		}
		if strings.HasPrefix(arg, "-") {
			name, _, _ := strings.Cut(strings.TrimPrefix(arg, "-"), "=")
			if accepted[name] {
				return true
			}
		}
	}
	return false
}

var executablePath = os.Executable

const singUsage = "Usage: chorus-review sing --profile ID --focus ID --review-bundle CLEAN_ABSOLUTE [--catalog fixture] [--quiet]\n       chorus-review sing --run RUN [--quiet]"
const cueUsage = "Usage: chorus-review cue RUN --answer FILE [--quiet]"

// Quiet is a presence-only long flag. Consumed values of existing selectors
// are not mistaken for flag tokens.
func invalidQuiet(args []string, valueFlags ...string) bool {
	seen := false
	for i := 0; i < len(args) && args[i] != "--"; i++ {
		name, _, hasValue := strings.Cut(args[i], "=")
		switch name {
		case "-quiet":
			return true
		case "--quiet":
			if seen || hasValue {
				return true
			}
			seen = true
		default:
			for _, flag := range valueFlags {
				if !hasValue && name == "--"+flag {
					i++
					break
				}
			}
		}
	}
	return false
}

func (h Handler) runSing(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if hasSingleDashFlag(args, "run", "profile", "focus", "review-bundle", "catalog") {
		fmt.Fprintln(stderr, "sing selectors require double-dash flags")
		return 2
	}
	if invalidQuiet(args, "run", "profile", "focus", "review-bundle", "catalog") {
		fmt.Fprintln(stderr, "sing accepts --quiet once, without a value")
		return 2
	}
	flags := flag.NewFlagSet("sing", flag.ContinueOnError)
	flags.SetOutput(stderr)
	setFlagUsage(flags, stderr, singUsage)
	quiet := flags.Bool("quiet", false, "suppress progress")
	var runPath, profile, focus, reviewBundle, catalogSelection exactStringFlag
	flags.Var(&runPath, "run", "continue one existing live run")
	flags.Var(&profile, "profile", "installed profile id")
	flags.Var(&focus, "focus", "installed focus id")
	flags.Var(&reviewBundle, "review-bundle", "clean absolute Review Bundle path")
	flags.Var(&catalogSelection, "catalog", "optional fixture target catalog")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "sing accepts no positional arguments")
		return 2
	}
	if runPath.count != 0 {
		if runPath.count != 1 || runPath.value == "" || profile.count != 0 || focus.count != 0 || reviewBundle.count != 0 || catalogSelection.count != 0 {
			fmt.Fprintln(stderr, "sing --run is mutually exclusive with initial selectors")
			return 2
		}
		ctx, display := h.attachProgress(ctx, *quiet)
		defer display.Close()
		result, err := h.Service.ContinueNativeCLI(ctx, runPath.value)
		if err != nil {
			if ctx.Err() != nil {
				fmt.Fprintln(stderr, "interrupted")
				return 130
			}
			return emitServiceFailure("sing", "sing_failed", stdout, stderr, result, err)
		}
		return emitSuccess(ctx, result, stdout, stderr)
	}
	if profile.count != 1 || focus.count != 1 || reviewBundle.count != 1 || catalogSelection.count > 1 || profile.value == "" || focus.value == "" || reviewBundle.value == "" {
		fmt.Fprintln(stderr, "initial sing requires exactly one --profile, --focus, and --review-bundle and at most one --catalog fixture")
		return 2
	}
	if !filepath.IsAbs(reviewBundle.value) || filepath.Clean(reviewBundle.value) != reviewBundle.value {
		fmt.Fprintln(stderr, "sing --review-bundle must be clean and absolute")
		return 2
	}
	if catalogSelection.count == 1 && catalogSelection.value != "fixture" {
		fmt.Fprintln(stderr, "sing --catalog accepts only fixture")
		return 2
	}
	selection := catalog.InitialSelection{ProfileID: profile.value, FocusID: focus.value, ReviewBundlePath: reviewBundle.value, FixtureCatalog: catalogSelection.value == "fixture"}
	discoverExecutable := h.ExecutablePath
	if discoverExecutable == nil {
		discoverExecutable = executablePath
	}
	executable, err := discoverExecutable()
	if err != nil {
		return emitSingFailure(stdout, stderr, err)
	}
	ctx, display := h.attachProgress(ctx, *quiet)
	defer display.Close()
	result, err := h.Service.Sing(ctx, runpkg.SingInput{ExecutablePath: executable, Selection: selection})
	if err != nil {
		if ctx.Err() != nil {
			fmt.Fprintln(stderr, "interrupted")
			return 130
		}
		return emitServiceFailure("sing", "sing_failed", stdout, stderr, result, err)
	}
	return emitSuccess(ctx, result, stdout, stderr)
}
func emitSingFailure(stdout, stderr io.Writer, cause error) int {
	return emitCommandFailure("sing", "sing_failed", stdout, stderr, cause)
}
func emitCommandFailure(command, code string, stdout, stderr io.Writer, cause error) int {
	return emitServiceFailure(command, code, stdout, stderr, runpkg.SingResult{}, cause)
}
func emitServiceFailure(command, code string, stdout, stderr io.Writer, result runpkg.SingResult, cause error) int {
	fmt.Fprintf(stderr, "%s: %v\n", command, cause)
	if result.Run == nil {
		result = runpkg.FailedCommandResult(command, code)
	} else {
		result.Command = command
		result.Outcome = "failed"
		failureCode := code
		result.FailureCode = &failureCode
	}
	if err := writeResult(stdout, result); err != nil {
		fmt.Fprintf(stderr, "%s result: %v\n", command, err)
	}
	return 1
}
func emitSuccess(ctx context.Context, result runpkg.SingResult, stdout, stderr io.Writer) int {
	display := runpkg.AttachedProgress(ctx)
	boundary := result.AttachedBoundary
	if result.Interrupted || result.Outcome != "succeeded" {
		boundary = progress.Milestone{}
	}
	if result.Outcome == "failed" && result.FailureDiagnostic != "" {
		fmt.Fprintf(stderr, "%s: %s\n", result.Command, result.FailureDiagnostic)
	}
	writeWarnings(stderr, result.Warnings)
	if result.NativeRecovery != nil {
		if boundary.Kind == progress.Waiting && result.NativeRecovery.Disclosure != nil {
			// The safety disclosure keeps its original place relative to baseline
			// warnings and report publication; its wait must precede it.
			display.Mark(boundary)
			boundary = progress.Milestone{}
		}
		var text strings.Builder
		result.NativeRecovery.WriteHuman(&text)
		fmt.Fprint(stderr, text.String())
	}
	result = publishReport(result, stderr)
	if result.Interrupted {
		fmt.Fprintln(stderr, "interrupted after bounded cleanup")
		return 130
	}
	if err := writeResult(stdout, result); err != nil {
		fmt.Fprintf(stderr, "%s result: %v\n", result.Command, err)
		return 1
	}
	if result.Outcome != "succeeded" {
		return 1
	}
	if result.Report != nil {
		display.Mark(boundary)
	}
	return 0
}
func writeResult(stdout io.Writer, result runpkg.SingResult) error {
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = stdout.Write(append(data, '\n'))
	return err
}
func (h Handler) runCue(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		fmt.Fprintln(stderr, "cue requires one run path before --answer")
		return 2
	}
	runPath, args := args[0], args[1:]
	if hasSingleDashFlag(args, "answer") {
		fmt.Fprintln(stderr, "cue requires --answer")
		return 2
	}
	if invalidQuiet(args, "answer") {
		fmt.Fprintln(stderr, "cue accepts --quiet once, without a value")
		return 2
	}
	flags := flag.NewFlagSet("cue", flag.ContinueOnError)
	flags.SetOutput(stderr)
	setFlagUsage(flags, stderr, cueUsage)
	quiet := flags.Bool("quiet", false, "suppress progress")
	var answer exactStringFlag
	flags.Var(&answer, "answer", "typed answer file")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || answer.count != 1 || answer.value == "" {
		fmt.Fprintln(stderr, "cue requires one run path and --answer")
		return 2
	}
	ctx, display := h.attachProgress(ctx, *quiet)
	defer display.Close()
	result, err := h.Service.Cue(ctx, runpkg.CueInput{RunPath: runPath, AnswerPath: answer.value})
	if err != nil {
		if ctx.Err() != nil {
			fmt.Fprintln(stderr, "interrupted")
			return 130
		}
		return emitServiceFailure("cue", "cue_failed", stdout, stderr, result, err)
	}
	return emitSuccess(ctx, result, stdout, stderr)
}
func runListen(args []string, stdout, stderr io.Writer) int {
	if hasSingleDashFlag(args, "format") {
		fmt.Fprintln(stderr, "listen requires --format")
		return 2
	}
	flags := flag.NewFlagSet("listen", flag.ContinueOnError)
	flags.SetOutput(stderr)
	setFlagUsage(flags, stderr, "Usage: chorus-review listen [--format human|json] RUN-OR-ARCHIVE")
	format := exactStringFlag{value: "human"}
	flags.Var(&format, "format", "human or json")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 1 || format.count > 1 || format.value != "human" && format.value != "json" {
		fmt.Fprintln(stderr, "listen requires exactly one run path")
		return 2
	}
	target := flags.Arg(0)
	var data []byte
	var warnings []store.Warning
	var err error
	info, statErr := os.Stat(target)
	switch {
	case statErr != nil:
		err = statErr
	case info.IsDir():
		data, warnings, err = runpkg.Listen(target, format.value)
	case info.Mode().IsRegular():
		data, warnings, err = listenArchive(target, format.value)
	default:
		err = fmt.Errorf("unsupported source type %s", info.Mode().Type())
	}
	writeWarnings(stderr, warnings)
	if err != nil {
		fmt.Fprintf(stderr, "listen: %v\n", err)
		if errors.Is(err, store.ErrRunBusy) {
			return 1
		}
		return 1
	}
	_, _ = stdout.Write(data)
	if len(data) == 0 || data[len(data)-1] != '\n' {
		_, _ = stdout.Write([]byte{'\n'})
	}
	return 0
}
func writeWarnings(stderr io.Writer, warnings []store.Warning) {
	for _, warning := range warnings {
		fmt.Fprintf(stderr, "warning: existing managed path %s has broader mode %04o; unchanged\n", warning.Path, warning.Mode.Perm())
	}
}
