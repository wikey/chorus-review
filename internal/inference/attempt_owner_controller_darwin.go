//go:build darwin && arm64 && cgo

package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// darwinOwnerSession is the controller's live, private handoff to its direct
// owner child. It never holds an anchor, a process group or signaling authority.
type darwinOwnerSession struct {
	cmd                  *exec.Cmd
	life                 *os.File
	release              *os.File
	status               *os.File
	wait                 <-chan error
	operation            time.Time
	attemptID, clientRef string
}

// prepareDarwinOwner creates a same-binary isolated owner but cannot release
// a selected start. T008 supplies the durable admission into this private
// transport. The existing ordinary launch entry still refuses on Darwin.
func prepareDarwinOwner(self string, req darwinOwnerInvocation, streams [3]*os.File) (_ *darwinOwnerSession, err error) {
	if !filepath.IsAbs(self) {
		return nil, syscall.EINVAL
	}
	for _, f := range streams {
		if f == nil {
			return nil, syscall.EINVAL
		}
	}
	if err := req.validate("owner", os.Getpid()); err != nil {
		return nil, err
	}
	operation, err := darwinLocalDeadline(req.OperationNS)
	if err != nil {
		return nil, err
	}
	execution, err := darwinLocalDeadline(req.ExecutionNS)
	if err != nil {
		return nil, err
	}
	if execution.After(operation) {
		execution = operation
	}
	data, err := marshalDarwinOwnerInvocation(req)
	if err != nil {
		return nil, err
	}
	var files []*os.File
	pipe := func() (*os.File, *os.File, error) {
		r, w, e := os.Pipe()
		if e == nil {
			files = append(files, r, w)
		}
		return r, w, e
	}
	defer func() {
		if err != nil {
			for _, f := range files {
				_ = f.Close()
			}
		}
	}()
	lifeR, lifeW, err := pipe()
	if err != nil {
		return nil, err
	}
	defer lifeR.Close()
	bootR, bootW, err := pipe()
	if err != nil {
		return nil, err
	}
	defer bootR.Close()
	defer bootW.Close()
	statusR, statusW, err := pipe()
	if err != nil {
		return nil, err
	}
	defer statusW.Close()
	releaseR, releaseW, err := pipe()
	if err != nil {
		return nil, err
	}
	defer releaseR.Close()
	if err = bootW.SetWriteDeadline(execution); err != nil {
		return nil, err
	}
	if err = releaseW.SetWriteDeadline(execution); err != nil {
		return nil, err
	}
	if err = statusR.SetReadDeadline(operation); err != nil {
		return nil, err
	}
	if !time.Now().Before(execution) {
		return nil, context.DeadlineExceeded
	}
	cmd := exec.Command(self, darwinOwnerMode, strconv.FormatInt(req.OperationNS, 10))
	if req.Binding != nil {
		cmd.Env = []string{}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = streams[0], streams[1], streams[2]
	cmd.ExtraFiles = []*os.File{lifeR, bootR, statusW, releaseR}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	session := &darwinOwnerSession{cmd: cmd, life: lifeW, release: releaseW, status: statusR, wait: wait, operation: operation, attemptID: req.AttemptID, clientRef: req.ClientRef}
	if err = errors.Join(lifeR.Close(), bootR.Close(), releaseR.Close(), statusW.Close()); err != nil {
		return session, err
	}
	n, err := bootW.Write(data)
	if n != len(data) && err == nil {
		err = io.ErrShortWrite
	}
	if err = errors.Join(bootW.Close(), err); err != nil {
		return session, err
	}
	return session, nil
}

func (s *darwinOwnerSession) closeRelease() error {
	f := s.release
	s.release = nil
	if f == nil {
		return nil
	}
	return f.Close()
}

func (s *darwinOwnerSession) grant(ctx context.Context) (possible bool, err error) {
	if s.release == nil {
		return false, syscall.EPERM
	}
	defer func() { err = errors.Join(err, s.closeRelease()) }()
	err = GuardCleanupStart(ctx, func() error {
		n, e := s.release.Write([]byte{darwinStartRelease})
		possible = n != 0
		if n != 1 && e == nil {
			return io.ErrShortWrite
		}
		return e
	})
	return possible, err
}

// receive observes only the current direct owner's private return. A scoped
// handoff on disk must instead go through the later first-admission path.
func (s *darwinOwnerSession) receive() (darwinOwnerReport, error) {
	var r darwinOwnerReport
	defer s.status.Close()
	data, err := io.ReadAll(io.LimitReader(s.status, 4097))
	if err != nil {
		return r, err
	}
	if len(data) > 4096 {
		return r, errors.New("Darwin owner report exceeds fixed bound")
	}
	if err = json.Unmarshal(data, &r); err != nil {
		return darwinOwnerReport{}, err
	}
	canonical, err := json.Marshal(r)
	if err != nil || !bytes.Equal(data, append(canonical, '\n')) {
		return darwinOwnerReport{}, errors.New("Darwin owner report is not one canonical frame")
	}
	if !time.Now().Before(s.operation) {
		return darwinOwnerReport{}, context.DeadlineExceeded
	}
	if r.AttemptID != s.attemptID || r.ClientRef != s.clientRef {
		return darwinOwnerReport{}, errors.New("Darwin owner report binding mismatch")
	}
	switch r.Start {
	case "not_started", "started", "unknown":
	default:
		return darwinOwnerReport{}, errors.New("Darwin owner report start state is invalid")
	}
	if r.Published && (!r.GroupSampled || !r.AnchorJoined || r.Start != "started" || r.Backstop) {
		return darwinOwnerReport{}, errors.New("Darwin owner report scope is inconsistent")
	}
	return r, nil
}

func (s *darwinOwnerSession) join() error {
	select {
	case err := <-s.wait:
		return err
	default:
	}
	if !time.Now().Before(s.operation) {
		return context.DeadlineExceeded
	}
	timer := time.NewTimer(time.Until(s.operation))
	defer timer.Stop()
	select {
	case err := <-s.wait:
		return err
	case <-timer.C:
		return context.DeadlineExceeded
	}
}

type darwinControlledResult struct {
	start                      ownerStartKnowledge
	process                    ProcessResultV2
	owner                      darwinOwnerReport
	ownerJoined, streamsJoined bool
	operation                  time.Time
}

const nativePreparedOwnerAvailable = true

func nativeLaunchPlatform() NativeRecipePlatform {
	build, err := syscall.Sysctl("kern.osversion")
	if err != nil {
		return NativeRecipePlatform{}
	}
	return NativeRecipePlatform{OS: "darwin", Arch: "arm64", Build: build}
}

func runPreparedNativeOwner(ctx context.Context, spec AttemptSpec, attempt Attempt, binding NativeOwnerBinding, argv []string, environment nativeLaunchEnvironment, stdin []byte) (nativeLaunchResult, bool, error) {
	out := nativeLaunchResult{start: ownerKnownNoStart}
	if !binding.Valid() || binding.AttemptNonce != attempt.Nonce || !validNativeRecipeEnvironment(environment.entries) {
		return out, false, errors.New("prepared native execution binding is invalid")
	}
	got, err := runDarwinOwnedControlledWithCredential(ctx, spec.ServerBinary, darwinOwnerInvocation{
		AttemptID: attempt.Nonce, ClientRef: spec.Profile.ClientRef, Argv: argv, Environment: &environment.entries,
		WorkDir: attempt.ClientWorkDir, EvidenceDir: attempt.EvidenceDir, Binding: &binding,
	}, spec.Profile.Limits, stdin, environment.opaque)
	out.start, out.process, out.operationBound = got.start, got.process, got.operation
	out.boundary = "darwin_scope_does_not_establish_full_cleanup"
	// A live join is separate from the owner's published receipt and from
	// selected process completion. It never upgrades full cleanup.
	return out, got.ownerJoined && got.streamsJoined, err
}

// When the selected status is lost after a possible start, exhaustion of
// the original execution bound is conservative. A received selected-exit
// report is not replaced by a timeout inferred from later stream expiry.
func darwinSelectedTimeExceeded(report darwinOwnerReport, received, executionElapsed bool, start ownerStartKnowledge) bool {
	if received {
		return report.TimeExceeded
	}
	return start == ownerStartUnknown && executionElapsed
}

// runDarwinOwnedControlled owns the direct owner and stream lifetimes. A
// bound preparation supplies the ordinary path's exact entry and environment.
func runDarwinOwnedControlled(ctx context.Context, self string, req darwinOwnerInvocation, limits Limits, stdin []byte) (darwinControlledResult, error) {
	return runDarwinOwnedControlledWithCredential(ctx, self, req, limits, stdin, "")
}

func runDarwinOwnedControlledWithCredential(ctx context.Context, self string, req darwinOwnerInvocation, limits Limits, stdin []byte, credential string) (darwinControlledResult, error) {
	startedAt := time.Now()
	execution, operation := timingBounds(ctx, startedAt, timingForAdmittedLimits(limits))
	out := darwinControlledResult{start: ownerKnownNoStart, operation: operation}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	execNS, opNS, err := darwinWireBounds(execution, operation)
	if err != nil {
		return out, err
	}
	req.Role, req.SenderPID = "owner", os.Getpid()
	req.ExecutionNS, req.OperationNS, req.GraceNS = execNS, opNS, int64(timingForAdmittedLimits(limits).grace)
	var files []*os.File
	pipe := func() (*os.File, *os.File, error) {
		r, w, e := os.Pipe()
		if e == nil {
			files = append(files, r, w)
		}
		return r, w, e
	}
	defer func() {
		for _, f := range files {
			_ = f.Close()
		}
	}()
	inR, inW, err := pipe()
	if err != nil {
		return out, err
	}
	outR, outW, err := pipe()
	if err != nil {
		return out, err
	}
	errR, errW, err := pipe()
	if err != nil {
		return out, err
	}
	s, prepErr := prepareDarwinOwner(self, req, [3]*os.File{inR, outW, errW})
	endErr := errors.Join(inR.Close(), outW.Close(), errW.Close())
	if s == nil {
		return out, errors.Join(prepErr, endErr)
	}
	defer s.life.Close()
	defer s.closeRelease()
	defer s.status.Close()
	watchStop, watchDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(watchDone)
		select {
		case <-ctx.Done():
			_ = s.life.Close()
		case <-watchStop:
		}
	}()
	defer func() { close(watchStop); <-watchDone }()
	stdout, stderr := &boundedBuffer{limit: limits.MaxStdoutBytes}, &boundedBuffer{limit: limits.MaxStderrBytes}
	type joinedCopy struct {
		index int
		err   error
		at    time.Time
	}
	copies := make(chan joinedCopy, 3)
	copyStream := func(i int, dst io.Writer, src io.Reader, endpoint *os.File) {
		go func() {
			_, e := io.Copy(dst, src)
			copies <- joinedCopy{i, errors.Join(e, endpoint.Close()), time.Now()}
		}()
	}
	copyStream(0, stdout, outR, outR)
	copyStream(1, stderr, errR, errR)
	copyStream(2, inW, bytes.NewReader(stdin), inW)
	var grantErr error
	if prepErr == nil && endErr == nil {
		var possible bool
		possible, grantErr = s.grant(ctx)
		if possible {
			out.start = ownerStartUnknown
		}
	} else {
		_ = s.closeRelease()
		_ = s.life.Close()
	}
	report, receiveErr := s.receive()
	if receiveErr == nil {
		out.owner = report
		switch report.Start {
		case "started":
			out.start = ownerKnownStarted
		case "not_started":
			out.start = ownerKnownNoStart
		}
	}
	joinErr := s.join()
	out.ownerJoined = joinErr == nil && time.Now().Before(operation)
	out.streamsJoined = endErr == nil
	force := time.NewTimer(max(0, time.Until(operation)))
	defer force.Stop()
	for consumed := 0; consumed < 3; consumed++ {
		var event joinedCopy
		select {
		case event = <-copies:
		case <-force.C:
			out.streamsJoined = false
			_ = outR.Close()
			_ = errR.Close()
			_ = inW.Close()
			event = <-copies
		}
		if !event.at.Before(operation) || event.err != nil && !(event.index == 2 && errors.Is(event.err, syscall.EPIPE) && out.start == ownerKnownStarted) {
			out.streamsJoined = false
		}
	}
	dataOut, truncOut := stdout.bytes()
	dataErr, truncErr := stderr.bytes()
	cleanOut, redactsOut := redactNativeCredentialStream(dataOut, truncOut, credential)
	cleanErr, redactsErr := redactNativeCredentialStream(dataErr, truncErr, credential)
	out.process = ProcessResultV2{
		Started: out.start == ownerKnownStarted, Stdout: cleanOut, Stderr: cleanErr, StdoutTruncated: truncOut, StderrTruncated: truncErr,
		StdoutRedactions: redactsOut, StderrRedactions: redactsErr, RedactionRuleset: redactionRuleset,
		TimeLimitExceeded: darwinSelectedTimeExceeded(report, receiveErr == nil, !time.Now().Before(execution), out.start), ElapsedMS: time.Since(startedAt).Milliseconds(),
	}
	if report.Exit != nil {
		out.process.ExitCode, out.process.ExitSignal = report.Exit.ExitCode, report.Exit.ExitSignal
	}
	return out, errors.Join(prepErr, endErr, grantErr, receiveErr, joinErr)
}
