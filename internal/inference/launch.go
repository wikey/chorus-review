package inference

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

const (
	generationSchemaFileName = "generation-schema.json"
	startedMarkerFileName    = "server-started.json"
)

// Attempt holds the per-attempt custody state: the controller-owned evidence
// directory (retained under run custody) and the distinct client working
// directory (hermetic, cleanup-verified).
type Attempt struct {
	Nonce                  string
	EvidenceDir            string
	ClientWorkDir          string
	GenerationSchemaSHA256 string
	GenerationSchemaPath   string
	// The prepared catalog wiring names only the known Chorus submission
	// server. This says nothing about other work the client might start.
	CatalogSubmissionBound bool
}

// PrepareAttempt creates the two directories, generates the correlation
// nonce, and materializes the exact generation-schema bytes into the evidence
// directory before launch.
func PrepareAttempt(attemptRoot string, schemaBytes []byte) (Attempt, error) {
	return prepareAttempt(attemptRoot, schemaBytes, os.MkdirAll, os.WriteFile, os.RemoveAll)
}

func prepareAttempt(attemptRoot string, schemaBytes []byte, mkdirAll func(string, os.FileMode) error, writeFile func(string, []byte, os.FileMode) error, removeAll func(string) error) (_ Attempt, err error) {
	if !filepath.IsAbs(attemptRoot) {
		return Attempt{}, errors.New("attempt root must be absolute")
	}
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return Attempt{}, err
	}
	nonce := hex.EncodeToString(nonceBytes)
	if err := mkdirAll(attemptRoot, 0o700); err != nil {
		return Attempt{}, err
	}
	attemptDir := filepath.Join(attemptRoot, "attempt-"+nonce)
	// Roll back only a parent created exclusively by this preparation. The
	// caller's root and any existing attempt custody are never removed.
	if err := os.Mkdir(attemptDir, 0o700); err != nil {
		return Attempt{}, err
	}
	defer func() {
		if err != nil {
			if cleanupErr := removeAll(attemptDir); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("remove partial attempt %q: %w", attemptDir, cleanupErr))
			}
		}
	}()
	evidenceDir := filepath.Join(attemptDir, "evidence")
	workDir := filepath.Join(attemptDir, "client-work")
	for _, dir := range []string{evidenceDir, workDir} {
		if err := mkdirAll(dir, 0o700); err != nil {
			return Attempt{}, err
		}
	}
	schemaPath := filepath.Join(evidenceDir, generationSchemaFileName)
	if err := writeFile(schemaPath, schemaBytes, 0o600); err != nil {
		return Attempt{}, err
	}
	return Attempt{
		Nonce:                  nonce,
		EvidenceDir:            evidenceDir,
		ClientWorkDir:          workDir,
		GenerationSchemaSHA256: digestHex(schemaBytes),
		GenerationSchemaPath:   schemaPath,
	}, nil
}

// StartedMarker is written by the server (or fixture writer) at initialize;
// its presence is what makes wiring_failure mechanically distinguishable from
// no_submission.
type StartedMarker struct {
	MarkerSchema         string `json:"marker_schema"`
	AttemptNonce         string `json:"attempt_nonce"`
	ProtocolRevision     string `json:"protocol_revision"`
	SchemaDigestVerified bool   `json:"schema_digest_verified"`
}

const StartedMarkerSchema = "chorus-review.server-started.v1"

// WriteStartedMarker records server initialization in the evidence directory.
func WriteStartedMarker(evidenceDir, nonce, protocolRevision string, schemaVerified bool) error {
	content, err := sealMarker(StartedMarker{MarkerSchema: StartedMarkerSchema, AttemptNonce: nonce, ProtocolRevision: protocolRevision, SchemaDigestVerified: schemaVerified})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(evidenceDir, startedMarkerFileName), content, 0o600)
}

func sealMarker(marker StartedMarker) ([]byte, error) {
	content, err := json.Marshal(marker)
	if err != nil {
		return nil, err
	}
	return append(content, '\n'), nil
}

// ReadStartedMarker reports whether the server reached initialize, and the
// protocol revision it declared.
func ReadStartedMarker(evidenceDir, nonce string) (bool, string) {
	raw, err := os.ReadFile(filepath.Join(evidenceDir, startedMarkerFileName))
	if err != nil {
		return false, ""
	}
	var marker StartedMarker
	if decodeStrictJSON(raw, &marker) != nil || marker.MarkerSchema != StartedMarkerSchema || marker.AttemptNonce != nonce {
		return false, ""
	}
	return true, marker.ProtocolRevision
}

// VerifyWorkDirCleanup retains predecessor cleanup semantics for v1 evidence.
func VerifyWorkDirCleanup(workDir string) (bool, error) {
	entries, err := os.ReadDir(workDir)
	if err != nil {
		return false, err
	}
	clean := len(entries) == 0
	return clean, os.RemoveAll(workDir)
}

// CleanupResult is literal structured cleanup evidence for process v2.
type CleanupResult struct {
	ExpectedInputsObserved []string `json:"expected_inputs_observed"`
	UnexpectedEntryCount   int      `json:"unexpected_entry_count"`
	RemovalAttempted       bool     `json:"removal_attempted"`
	RemovalSucceeded       bool     `json:"removal_succeeded"`
	DirectoryAbsent        bool     `json:"directory_absent"`
	Clean                  bool     `json:"clean"`
}

// CleanupWorkDirV2 inspects top-level names, invokes removal even when the
// directory is absent, and verifies post-removal absence.
func CleanupWorkDirV2(workDir string, expected []string) CleanupResult {
	return cleanupWorkDirV2(workDir, expected, os.RemoveAll, os.Stat)
}

func cleanupWorkDirV2(workDir string, expected []string, removeAll func(string) error, stat func(string) (os.FileInfo, error)) CleanupResult {
	result := CleanupResult{ExpectedInputsObserved: []string{}, RemovalAttempted: true}
	observed := map[string]bool{}
	entries, err := os.ReadDir(workDir)
	if err == nil {
		for _, entry := range entries {
			observed[entry.Name()] = true
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		result.UnexpectedEntryCount++
	}
	allowed := map[string]bool{}
	for _, name := range expected {
		allowed[name] = true
		if observed[name] {
			result.ExpectedInputsObserved = append(result.ExpectedInputsObserved, name)
		}
	}
	for name := range observed {
		if !allowed[name] {
			result.UnexpectedEntryCount++
		}
	}
	result.RemovalSucceeded = removeAll(workDir) == nil
	_, err = stat(workDir)
	result.DirectoryAbsent = errors.Is(err, os.ErrNotExist)
	result.Clean = result.UnexpectedEntryCount == 0 && result.RemovalSucceeded && result.DirectoryAbsent
	return result
}

// ProcessResult retains the predecessor v1 process-evidence reader shape.
// Fresh current dispatch projects ProcessResultV2 instead.
type ProcessResult struct {
	Started           bool
	ExitCode          *int
	ExitSignal        string
	Stdout            []byte
	Stderr            []byte
	StdoutTruncated   bool
	StderrTruncated   bool
	StdoutRedactions  int
	StderrRedactions  int
	ElapsedMS         int64 `json:"elapsed_ms"`
	RedactionRuleset  string
	RunningIdentity   RunningIdentity
	TimeLimitExceeded bool
}

// nativeLaunchResult is platform-neutral live producer evidence. It is not persisted.
type nativeLaunchResult struct {
	process        ProcessResultV2
	start          ownerStartKnowledge
	complete       bool
	boundary       string
	operationBound time.Time
}

// ProcessResultV2 excludes sampled running-image evidence by construction.
type ProcessResultV2 struct {
	Started           bool   `json:"started"`
	ExitCode          *int   `json:"exit_code,omitempty"`
	ExitSignal        string `json:"exit_signal,omitempty"`
	Stdout            []byte `json:"stdout,omitempty"`
	Stderr            []byte `json:"stderr,omitempty"`
	StdoutTruncated   bool   `json:"stdout_truncated"`
	StderrTruncated   bool   `json:"stderr_truncated"`
	StdoutRedactions  int    `json:"stdout_redactions"`
	StderrRedactions  int    `json:"stderr_redactions"`
	ElapsedMS         int64  `json:"elapsed_ms"`
	RedactionRuleset  string `json:"redaction_ruleset"`
	TimeLimitExceeded bool   `json:"time_limit_exceeded"`
}

// RunningIdentity retains the predecessor v1 reader shape. Current launch
// paths neither sample nor emit live process-image identity.
type RunningIdentity struct {
	Status   string `json:"status"`
	Realpath string `json:"realpath,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
}

// LaunchClient runs the client executable under process-group custody with
// the profile limits. The attempt time limit is decided solely by this
// controller clock; exceeding it terminates the whole process group.
func LaunchClient(ctx context.Context, argv, environment []string, workDir string, limits Limits) ProcessResult {
	return launchClient(ctx, argv, environment, workDir, limits, nil)
}

func launchClient(ctx context.Context, argv, environment []string, workDir string, limits Limits, stdin []byte) ProcessResult {
	return launchClientMode(ctx, argv, environment, workDir, limits, stdin)
}

func launchClientV2(ctx context.Context, argv []string, workDir string, limits Limits, stdin []byte) ProcessResultV2 {
	result := launchClientMode(ctx, argv, nil, workDir, limits, stdin)
	return ProcessResultV2{Started: result.Started, ExitCode: result.ExitCode, ExitSignal: result.ExitSignal, Stdout: result.Stdout, Stderr: result.Stderr, StdoutTruncated: result.StdoutTruncated, StderrTruncated: result.StderrTruncated, StdoutRedactions: result.StdoutRedactions, StderrRedactions: result.StderrRedactions, ElapsedMS: result.ElapsedMS, RedactionRuleset: result.RedactionRuleset, TimeLimitExceeded: result.TimeLimitExceeded}
}

func launchClientMode(ctx context.Context, argv, environment []string, workDir string, limits Limits, stdin []byte) ProcessResult {
	return launchClientModeWithOps(ctx, argv, environment, workDir, limits, stdin, defaultLaunchProcessOps())
}

type launchProcessOps struct {
	pipe     func() (*os.File, *os.File, error)
	waitable func(int) (bool, error)
	signal   func(int, syscall.Signal) error
	now      func() time.Time
	sleep    func(time.Duration)
}

func defaultLaunchProcessOps() launchProcessOps {
	return launchProcessOps{pipe: os.Pipe, waitable: waitLaunchedChild, now: time.Now, sleep: time.Sleep, signal: func(pid int, signal syscall.Signal) error {
		return syscall.Kill(-pid, signal)
	}}
}

func launchClientModeWithOps(ctx context.Context, argv, environment []string, workDir string, limits Limits, stdin []byte, ops launchProcessOps) ProcessResult {
	result := ProcessResult{}
	if len(argv) == 0 {
		return result
	}
	if ctx.Err() != nil {
		result.TimeLimitExceeded = true
		return result
	}
	// Refuse an unavailable nonreaping wait before creating a client. The
	// current process itself cannot be one of its own waitable children.
	if _, err := ops.waitable(os.Getpid()); !errors.Is(err, syscall.ECHILD) {
		result.Stderr = []byte(fmt.Sprintf("nonreaping child wait unavailable: %v", err))
		return result
	}
	timing := timingForAdmittedLimits(limits)
	command := exec.Command(argv[0], argv[1:]...)
	command.Dir = workDir
	command.Env = environment
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout := &boundedBuffer{limit: limits.MaxStdoutBytes}
	stderr := &boundedBuffer{limit: limits.MaxStderrBytes}
	var owned []*os.File
	closeOwned := func() {
		for _, file := range owned {
			_ = file.Close()
		}
	}
	defer closeOwned()
	newPipe := func() (*os.File, *os.File, error) {
		reader, writer, err := ops.pipe()
		for _, file := range []*os.File{reader, writer} {
			if file != nil {
				owned = append(owned, file)
			}
		}
		return reader, writer, err
	}
	stdoutRead, stdoutWrite, err := newPipe()
	if err != nil {
		result.Stderr = []byte(err.Error())
		return result
	}
	stderrRead, stderrWrite, err := newPipe()
	if err != nil {
		result.Stderr = []byte(err.Error())
		return result
	}
	command.Stdout, command.Stderr = stdoutWrite, stderrWrite
	var stdinRead, stdinWrite *os.File
	if stdin != nil {
		stdinRead, stdinWrite, err = newPipe()
		if err != nil {
			result.Stderr = []byte(err.Error())
			return result
		}
		command.Stdin = stdinRead
	}
	if err := GuardCleanupStart(ctx, command.Start); err != nil {
		if ctx.Err() != nil {
			result.TimeLimitExceeded = true
		} else {
			result.Stderr = []byte(err.Error())
		}
		return result
	}
	result.Started = true
	launchedAt := ops.now()
	execBound, operationBound := timingBounds(ctx, launchedAt, timing)
	_ = stdoutWrite.Close()
	_ = stderrWrite.Close()
	if stdinRead != nil {
		_ = stdinRead.Close()
	}
	completedStreams := make(chan error, 3)
	copies := 0
	var copyErrors error
	copyStream := func(dst io.Writer, src io.Reader, end *os.File) {
		copies++
		go func() {
			_, copyErr := io.Copy(dst, src)
			completedStreams <- errors.Join(copyErr, end.Close())
		}()
	}
	copyStream(stdout, stdoutRead, stdoutRead)
	copyStream(stderr, stderrRead, stderrRead)
	if stdinWrite != nil {
		copyStream(stdinWrite, bytes.NewReader(stdin), stdinWrite)
	}
	// Cmd.Wait reaps before joining its internal stream copiers. Own these
	// pipes instead, retaining the direct child until no group signal can
	// remain. This reserves a numeric target, not descendant quiescence.
	timer := time.NewTimer(max(execBound.Sub(ops.now()), 0))
	defer timer.Stop()
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	joined := 0
	waitable := false
	var ownershipErr error
waitForOwnedWork:
	for {
		if !waitable {
			waitable, ownershipErr = ops.waitable(command.Process.Pid)
			if ownershipErr != nil {
				// An invalid child observation supplies no borrowed-PGID
				// signal authority. Disclose the possible capture loss.
				closeOwned()
				break
			}
		}
		if ctx.Err() != nil || !ops.now().Before(execBound) {
			result.TimeLimitExceeded = true
			terminateGroup(command.Process.Pid, timing.grace, operationBound, ops)
			break
		}
		if waitable && joined == copies {
			break
		}
		select {
		case copyErr := <-completedStreams:
			copyErrors = errors.Join(copyErrors, copyErr)
			joined++
		case <-poll.C:
		case <-timer.C:
			result.TimeLimitExceeded = true
			terminateGroup(command.Process.Pid, timing.grace, operationBound, ops)
			break waitForOwnedWork
		case <-ctx.Done():
			result.TimeLimitExceeded = true
			terminateGroup(command.Process.Pid, timing.grace, operationBound, ops)
			break waitForOwnedWork
		}
	}
	if stdinWrite != nil {
		_ = stdinWrite.Close()
	}
	for joined < copies {
		copyErrors = errors.Join(copyErrors, <-completedStreams)
		joined++
	}
	_ = command.Wait()
	if state := command.ProcessState; state != nil {
		if status, ok := state.Sys().(syscall.WaitStatus); ok {
			if status.Exited() {
				code := status.ExitStatus()
				result.ExitCode = &code
			} else if status.Signaled() {
				result.ExitSignal = status.Signal().String()
			}
		}
	}
	// Capture-time redaction: raw client output never leaves this function,
	// so every present and future persistence path stores redacted bytes.
	// Streams are bounded first, then redacted; a credential clipped by the
	// byte bound may evade the patterns, which the truncation flag discloses.
	if ownershipErr != nil {
		stdout.truncated, stderr.truncated = true, true
		_, _ = stderr.Write([]byte("\ncleanup process wait: " + ownershipErr.Error()))
	}
	result.RedactionRuleset = redactionRuleset
	rawStdout, stdoutTruncated := stdout.bytes()
	rawStderr, stderrTruncated := stderr.bytes()
	result.Stdout, result.StdoutRedactions = redactStream(rawStdout)
	result.Stderr, result.StderrRedactions = redactStream(rawStderr)
	result.StdoutTruncated, result.StderrTruncated = stdoutTruncated, stderrTruncated
	// Verified controller-clock evidence only (spec 031 FR-013): nothing
	// gates or triggers on elapsed time.
	result.ElapsedMS = time.Since(launchedAt).Milliseconds()
	return result
}

// Cancellation requests termination but do not invalidate joins observed before
// the original operation deadline. An expired deadline cannot establish cleanup.
func cleanupWithinOperationDeadline(ctx context.Context, observedAt time.Time) bool {
	if err := ctx.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return false
	}
	deadline, bounded := ctx.Deadline()
	return !bounded || observedAt.Before(deadline)
}

func terminateGroup(pid int, grace time.Duration, operationBound time.Time, ops launchProcessOps) {
	_ = ops.signal(pid, syscall.SIGTERM)
	// The caller retains its unreaped leader through the final signal.
	// Issuance alone establishes neither descendant nor remote completion.
	remaining := operationBound.Sub(ops.now())
	if wait := min(grace, remaining); wait > 0 {
		ops.sleep(wait)
	}
	_ = ops.signal(pid, syscall.SIGKILL)
}

type boundedBuffer struct {
	limit     int
	data      []byte
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - len(b.data)
	if remaining > 0 {
		kept := p
		if len(kept) > remaining {
			kept = kept[:remaining]
			b.truncated = true
		}
		b.data = append(b.data, kept...)
	} else if len(p) > 0 {
		b.truncated = true
	}
	return len(p), nil
}

func (b *boundedBuffer) bytes() ([]byte, bool) { return b.data, b.truncated }
