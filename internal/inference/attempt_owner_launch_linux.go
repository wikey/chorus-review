//go:build linux

package inference

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"sync"
	"syscall"
	"time"
)

type nativeIOOps struct {
	pipe        func() (*os.File, *os.File, error)
	close       func(*os.File) error
	wrapWriter  func(int, io.Writer) io.Writer
	beforeStart func([3]*os.File) error
	afterStart  func(ownerStartKnowledge)
	dropFrame   func(ownerFrame) bool
}

type nativeEndpoint struct {
	file     *os.File
	closeFn  func(*os.File) error
	once     sync.Once
	closedAt time.Time
	closeErr error
}

func (e *nativeEndpoint) close() error {
	e.once.Do(func() {
		e.closeErr = e.closeFn(e.file)
		e.closedAt = time.Now()
	})
	return e.closeErr
}

type nativeCopyJoin struct {
	index                 int
	transferErr, closeErr error
	genuineEOF            bool
	observedAt            time.Time
}

func nativeBounds(ctx context.Context, timing admittedTiming, now time.Time) (time.Time, time.Time) {
	return timingBounds(ctx, now, timing)
}

func runNativeOwned(ctx context.Context, argv []string, workDir string, limits Limits, stdin []byte, stdoutLimit, stderrLimit int, attemptID, clientRef string) (nativeLaunchResult, error) {
	return runNativeOwnedWithIO(ctx, argv, workDir, limits, stdin, stdoutLimit, stderrLimit, attemptID, clientRef, nativeIOOps{})
}

func runNativeOwnedWithIO(ctx context.Context, argv []string, workDir string, limits Limits, stdin []byte, stdoutLimit, stderrLimit int, attemptID, clientRef string, ops nativeIOOps) (nativeLaunchResult, error) {
	var out nativeLaunchResult
	if len(argv) == 0 {
		return out, errors.New("empty native client argv")
	}
	if ops.pipe == nil {
		ops.pipe = os.Pipe
	}
	if ops.close == nil {
		ops.close = func(file *os.File) error { return file.Close() }
	}
	if ops.wrapWriter == nil {
		ops.wrapWriter = func(_ int, writer io.Writer) io.Writer { return writer }
	}
	startedAt := time.Now()
	timing := timingForAdmittedLimits(limits)
	execBound, opBound := nativeBounds(ctx, timing, startedAt)
	out.operationBound = opBound
	if !execBound.After(startedAt) || !opBound.After(startedAt) {
		return out, ctx.Err()
	}
	newPipe := func() (*nativeEndpoint, *nativeEndpoint, error) {
		r, w, err := ops.pipe()
		if err != nil {
			if r != nil {
				_ = ops.close(r)
			}
			if w != nil {
				_ = ops.close(w)
			}
			return nil, nil, err
		}
		return &nativeEndpoint{file: r, closeFn: ops.close}, &nativeEndpoint{file: w, closeFn: ops.close}, nil
	}
	inR, inW, err := newPipe()
	if err != nil {
		return out, err
	}
	outR, outW, err := newPipe()
	if err != nil {
		_ = inR.close()
		_ = inW.close()
		return out, err
	}
	errR, errW, err := newPipe()
	if err != nil {
		_ = inR.close()
		_ = inW.close()
		_ = outR.close()
		_ = outW.close()
		return out, err
	}
	endpoints := []*nativeEndpoint{inR, inW, outR, outW, errR, errW}
	defer func() {
		for _, endpoint := range endpoints {
			_ = endpoint.close()
		}
	}()
	if ops.beforeStart != nil {
		if err := ops.beforeStart([3]*os.File{inR.file, outW.file, errW.file}); err != nil {
			return out, err
		}
	}
	owner, prepErr := prepareAttemptOwner(ctx, ownerInvocation{AttemptNonce: attemptID, ClientRef: clientRef, Executable: argv[0], Argv: argv, WorkDir: workDir}, [3]*os.File{inR.file, outW.file, errW.file}, execBound, opBound, timing.grace)
	if owner == nil {
		return out, prepErr
	}
	owner.dropFrame = ops.dropFrame
	if prepErr == nil {
		startErr := GuardCleanupStart(ctx, func() error {
			out.start = owner.Start(ctx)
			if out.start == ownerStartUnknown {
				return &NativeStartUncertainError{Observation: CleanupObservation{State: CleanupUnknown, AttemptID: attemptID, ClientRef: clientRef, Reason: "external_client_start_uncertain"}}
			}
			return nil
		})
		if startErr != nil && out.start == ownerStartUnknown {
			prepErr = startErr
		}
	}
	// Parent owns exactly these three helper-facing closes. Preserve the first
	// close result even when later endpoint cleanup is required.
	_ = inR.close()
	_ = outW.close()
	_ = errW.close()
	stdout, stderr := &boundedBuffer{limit: stdoutLimit}, &boundedBuffer{limit: stderrLimit}
	copyDone := make(chan nativeCopyJoin, 3)
	copyStart := func(index int, dst io.Writer, src *nativeEndpoint) {
		go func() {
			_, copyErr := io.Copy(dst, src.file)
			closeErr := src.close()
			copyDone <- nativeCopyJoin{index: index, transferErr: copyErr, closeErr: closeErr, genuineEOF: copyErr == nil, observedAt: time.Now()}
		}()
	}
	copyStart(0, ops.wrapWriter(0, stdout), outR)
	copyStart(1, ops.wrapWriter(1, stderr), errR)
	go func() {
		_, copyErr := io.Copy(inW.file, bytes.NewReader(stdin))
		closeErr := inW.close()
		copyDone <- nativeCopyJoin{index: 2, transferErr: copyErr, closeErr: closeErr, genuineEOF: copyErr == nil, observedAt: time.Now()}
	}()
	watchDone := make(chan struct{})
	watchObserved := time.Time{}
	watchStop := make(chan struct{})
	go func() {
		defer close(watchDone)
		select {
		case <-ctx.Done():
			_ = owner.Cancel()
			watchObserved = time.Now()
		case <-watchStop:
			watchObserved = time.Now()
		}
	}()
	if ops.afterStart != nil {
		ops.afterStart(out.start)
	}
	owned := owner.Finish()
	close(watchStop)
	<-watchDone
	joins := [3]nativeCopyJoin{}
	joined := [3]bool{}
	forced := [3]bool{}
	remaining := 3
	copyTimer := time.NewTimer(max(time.Until(opBound), 0))
	for remaining > 0 {
		select {
		case join := <-copyDone:
			joins[join.index] = join
			joined[join.index] = true
			remaining--
		case <-copyTimer.C:
			// Prefer observations already completed by the original bound before
			// forcing only endpoints whose jobs remain outstanding.
			draining := true
			for remaining > 0 && draining {
				select {
				case join := <-copyDone:
					joins[join.index] = join
					joined[join.index] = true
					remaining--
				default:
					draining = false
				}
			}
			for i, endpoint := range []*nativeEndpoint{outR, errR, inW} {
				if !joined[i] {
					forced[i] = true
					_ = endpoint.close()
				}
			}
			for remaining > 0 {
				join := <-copyDone
				joins[join.index] = join
				joined[join.index] = true
				remaining--
			}
		}
	}
	if !copyTimer.Stop() {
		select {
		case <-copyTimer.C:
		default:
		}
	}
	allCloseOK := true
	closeObservedWithin := true
	for _, endpoint := range endpoints {
		if endpoint.closeErr != nil {
			allCloseOK = false
		}
		if endpoint.closedAt.IsZero() || !endpoint.closedAt.Before(opBound) {
			closeObservedWithin = false
		}
	}
	streamsComplete := allCloseOK && closeObservedWithin && !watchObserved.IsZero() && watchObserved.Before(opBound)
	for i, join := range joins {
		if forced[i] || !join.observedAt.Before(opBound) || join.closeErr != nil {
			streamsComplete = false
		}
		if i < 2 && (join.transferErr != nil || !join.genuineEOF) {
			streamsComplete = false
		}
		if i == 2 && join.transferErr != nil && !(errors.Is(join.transferErr, syscall.EPIPE) && owned.EstablishedComplete()) {
			streamsComplete = false
		}
	}
	redactedOut, outRedactions := redactStream(stdout.data)
	redactedErr, errRedactions := redactStream(stderr.data)
	out.process = ProcessResultV2{Started: owned.StartKnown == ownerKnownStarted, ExitCode: owned.ExitCode, ExitSignal: owned.ExitSignal, Stdout: redactedOut, Stderr: redactedErr, StdoutTruncated: stdout.truncated, StderrTruncated: stderr.truncated, StdoutRedactions: outRedactions, StderrRedactions: errRedactions, RedactionRuleset: redactionRuleset, TimeLimitExceeded: ctx.Err() != nil || !time.Now().Before(execBound), ElapsedMS: func() int64 {
		if owned.StartObservedAt.IsZero() {
			return 0
		}
		return time.Since(owned.StartObservedAt).Milliseconds()
	}()}
	out.start = owned.StartKnown
	out.complete = owned.EstablishedComplete() && streamsComplete && time.Now().Before(opBound)
	out.boundary = owned.Boundary
	if !out.complete && out.boundary == "" {
		out.boundary = "native stream, close, cancellation, or bound observation unestablished"
	}
	if prepErr != nil {
		return out, prepErr
	}
	return out, nil
}
