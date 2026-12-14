//go:build darwin && arm64 && cgo

package inference

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// takeDarwinOwnerPipe adopts a descriptor from the private bootstrap layout.
// The caller owns fd on failure. The returned File owns it on success.
func takeDarwinOwnerPipe(fd int, purpose string, writable, control bool) (*os.File, error) {
	if fd < 3 {
		return nil, unix.EINVAL
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return nil, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFIFO {
		return nil, unix.EINVAL
	}
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil {
		return nil, err
	}
	access := unix.O_RDONLY
	if writable {
		access = unix.O_WRONLY
	}
	if flags&unix.O_ACCMODE != access {
		return nil, unix.EINVAL
	}
	if _, err := unix.FcntlInt(uintptr(fd), unix.F_SETFD, unix.FD_CLOEXEC); err != nil {
		return nil, err
	}
	// A control endpoint must be pollable after adoption so its owner can
	// stop waiting at the fixed bound. Leave forwarded stream flags alone.
	if control {
		if err := unix.SetNonblock(fd, true); err != nil {
			return nil, err
		}
	}
	return os.NewFile(uintptr(fd), purpose), nil
}

func darwinMonotonicNS() (int64, error) {
	var ts unix.Timespec
	// CLOCK_UPTIME_RAW uses mach_absolute_time, the same clock as Go's
	// Darwin monotonic deadlines. CLOCK_MONOTONIC is a different clock.
	if err := unix.ClockGettime(unix.CLOCK_UPTIME_RAW, &ts); err != nil {
		return 0, err
	}
	return ts.Nano(), nil
}

// Transmit an absolute same-host monotonic deadline, not a fresh timeout.
// Conversion latency can shorten a bound but must not extend it.
func darwinWireDeadline(deadline time.Time) (int64, error) {
	sample := time.Now()
	mono, err := darwinMonotonicNS()
	if err != nil {
		return 0, err
	}
	remaining := deadline.Sub(sample) - time.Since(sample)
	if remaining <= 0 {
		return 0, context.DeadlineExceeded
	}
	if int64(remaining) > math.MaxInt64-mono {
		return 0, unix.EOVERFLOW
	}
	return mono + int64(remaining), nil
}

// Convert both fixed endpoints on one scale. In particular, zero grace has
// identical execution and operation endpoints even at nanosecond precision.
func darwinWireBounds(execution, operation time.Time) (int64, int64, error) {
	if execution.IsZero() || operation.Before(execution) {
		return 0, 0, unix.EINVAL
	}
	end, err := darwinWireDeadline(operation)
	if err != nil {
		return 0, 0, err
	}
	return end - int64(operation.Sub(execution)), end, nil
}

func darwinLocalDeadline(wire int64) (time.Time, error) {
	sample := time.Now()
	mono, err := darwinMonotonicNS()
	if err != nil {
		return time.Time{}, err
	}
	if wire <= mono {
		return time.Time{}, context.DeadlineExceeded
	}
	return sample.Add(time.Duration(wire - mono)), nil
}

// The current Darwin host argv plus environment ceiling is 1 MiB. Reserve
// enough for worst-case JSON escaping of that input and the bound metadata.
const darwinInvocationBytes = 8 << 20

type darwinOwnerInvocation struct {
	Role        string              `json:"role"`
	SenderPID   int                 `json:"sender_pid"`
	AttemptID   string              `json:"attempt_id"`
	ClientRef   string              `json:"client_ref"`
	Argv        []string            `json:"argv"`
	Environment *[]string           `json:"environment,omitempty"`
	WorkDir     string              `json:"work_dir"`
	EvidenceDir string              `json:"evidence_dir,omitempty"`
	Binding     *NativeOwnerBinding `json:"binding,omitempty"`
	ExecutionNS int64               `json:"execution_ns"`
	OperationNS int64               `json:"operation_ns"`
	GraceNS     int64               `json:"grace_ns"`
}

func (req darwinOwnerInvocation) validate(role string, kernelParent int) error {
	if (role != "owner" && role != "anchor") || req.Role != role || kernelParent <= 1 || req.SenderPID != kernelParent {
		return errors.New("Darwin owner invocation has no matching immediate parent and role")
	}
	if req.ExecutionNS <= 0 || req.OperationNS < req.ExecutionNS || req.GraceNS < 0 {
		return errors.New("Darwin owner invocation has invalid fixed bounds")
	}
	if req.AttemptID == "" || req.ClientRef == "" || len(req.Argv) == 0 || !filepath.IsAbs(req.Argv[0]) || !filepath.IsAbs(req.WorkDir) || filepath.Clean(req.WorkDir) != req.WorkDir {
		return errors.New("Darwin owner invocation is incomplete")
	}
	if role == "owner" {
		if filepath.Base(req.WorkDir) != "client-work" || req.EvidenceDir != filepath.Join(filepath.Dir(req.WorkDir), "evidence") {
			return errors.New("Darwin owner requires the prepared attempt evidence directory")
		}
		if req.Binding != nil && (!req.Binding.Valid() || req.Binding.AttemptNonce != req.AttemptID) {
			return errors.New("Darwin owner invocation differs from prepared entry binding")
		}
	} else if req.EvidenceDir != "" || req.Binding != nil {
		return errors.New("Darwin anchor must not receive evidence custody")
	}
	if (role == "owner" && req.Binding != nil && req.Environment == nil) || (req.Environment != nil && !validNativeRecipeEnvironment(*req.Environment)) {
		return errors.New("Darwin owner requires a valid explicit recipe environment")
	}
	wireString := func(s string) bool { return utf8.ValidString(s) && strings.IndexByte(s, 0) < 0 }
	if !wireString(req.AttemptID) || !wireString(req.ClientRef) || !wireString(req.WorkDir) {
		return errors.New("Darwin owner invocation has an invalid identity or working directory")
	}
	for _, arg := range req.Argv {
		if !wireString(arg) {
			return errors.New("Darwin owner invocation has an invalid argument")
		}
	}
	return nil
}

func marshalDarwinOwnerInvocation(req darwinOwnerInvocation) ([]byte, error) {
	if err := req.validate(req.Role, req.SenderPID); err != nil {
		return nil, err
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if len(data) > darwinInvocationBytes {
		return nil, errors.New("Darwin owner invocation exceeds pipe transfer bound")
	}
	return data, nil
}

// The parent writes exactly one canonical envelope and closes the dedicated
// pipe. On real inherited endpoints a fixed read deadline bounds this read.
func readDarwinOwnerInvocation(r io.Reader, role string, kernelParent int) (darwinOwnerInvocation, error) {
	var req darwinOwnerInvocation
	data, err := io.ReadAll(io.LimitReader(r, darwinInvocationBytes+1))
	if err != nil {
		return req, err
	}
	if len(data) > darwinInvocationBytes {
		return req, errors.New("Darwin owner invocation exceeds pipe transfer bound")
	}
	if err = json.Unmarshal(data, &req); err != nil {
		return darwinOwnerInvocation{}, err
	}
	canonical, err := json.Marshal(req)
	if err != nil || !bytes.Equal(data, canonical) {
		return darwinOwnerInvocation{}, errors.New("Darwin owner invocation contains noncanonical or unexpected data")
	}
	if err = req.validate(role, kernelParent); err != nil {
		return darwinOwnerInvocation{}, err
	}
	return req, nil
}

const darwinStartRelease byte = 'G'

type darwinAnchorNotice struct {
	Kind       string `json:"kind"`
	ExitCode   *int   `json:"exit_code,omitempty"`
	ExitSignal string `json:"exit_signal,omitempty"`
}

// serveDarwinAnchor accepts only the inherited three-pipe layout. Only the
// immediate owner decides whether to release the selected child, and only
// that owner is allowed to signal the group. The anchor reports direct child
// status but makes no cleanup claim.
// Replace the forwarded pipes but keep 0, 1 and 2 allocated. Subsequent
// opens must not reuse the descriptor numbers of the Go standard files.
func releaseDarwinForwardedStdio() error {
	fd, err := unix.Open(os.DevNull, unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if fd < 3 {
		return errors.New("forwarded standard descriptor was absent")
	}
	var replaceErr error
	for target := 0; target < 3; target++ {
		replaceErr = errors.Join(replaceErr, unix.Dup2(fd, target))
	}
	return replaceErr
}

func serveDarwinAnchor(wireOp int64) error {
	operation, err := darwinLocalDeadline(wireOp)
	if err != nil {
		return err
	}
	pid, parent := os.Getpid(), os.Getppid()
	sid, err := unix.Getsid(0)
	if err != nil || sid != pid || syscall.Getpgrp() != pid || parent <= 1 {
		return errors.New("Darwin anchor lacks its own session or immediate owner")
	}
	boot, err := takeDarwinOwnerPipe(3, "anchor invocation", false, true)
	if err != nil {
		return err
	}
	defer boot.Close()
	release, err := takeDarwinOwnerPipe(4, "anchor start release", false, true)
	if err != nil {
		return err
	}
	defer release.Close()
	status, err := takeDarwinOwnerPipe(5, "anchor status", true, true)
	if err != nil {
		return err
	}
	defer status.Close()
	if err := boot.SetReadDeadline(operation); err != nil {
		return err
	}
	if err := status.SetWriteDeadline(operation); err != nil {
		return err
	}
	req, err := readDarwinOwnerInvocation(boot, "anchor", parent)
	if err != nil {
		return err
	}
	if req.OperationNS != wireOp || os.Getppid() != parent {
		return errors.New("Darwin anchor has mismatched operation or owner")
	}
	if err := boot.Close(); err != nil {
		return err
	}
	writer := json.NewEncoder(status)
	message := func(kind string) error { return writer.Encode(darwinAnchorNotice{Kind: kind}) }
	execution, err := darwinLocalDeadline(req.ExecutionNS)
	if errors.Is(err, context.DeadlineExceeded) {
		return message("not_started")
	}
	if err != nil {
		return err
	}
	if execution.After(operation) {
		execution = operation
	}
	if err := release.SetReadDeadline(execution); err != nil {
		return err
	}
	// Keep the anchor alive to report the selected child on group TERM.
	// A caught disposition is reset when the selected executable execs.
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	defer signal.Stop(term)
	if err := message("ready"); err != nil {
		return err
	}
	var gate [2]byte
	n, gateErr := io.ReadFull(release, gate[:])
	if n != 1 || gate[0] != darwinStartRelease || !errors.Is(gateErr, io.ErrUnexpectedEOF) || os.Getppid() != parent || !time.Now().Before(execution) {
		return message("not_started")
	}
	if err := release.Close(); err != nil {
		return err
	}
	select {
	case <-term:
		return message("not_started")
	default:
	}
	cmd := &exec.Cmd{Path: req.Argv[0], Args: req.Argv, Dir: req.WorkDir, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
	if req.Environment != nil {
		cmd.Env = *req.Environment
	}
	if err := cmd.Start(); err != nil {
		return message("not_started")
	}
	// The selected process alone holds its sides of the streams after start.
	closeErr := releaseDarwinForwardedStdio()
	startErr := message("started")
	waitErr := cmd.Wait()
	if startErr != nil || closeErr != nil {
		return errors.Join(startErr, closeErr)
	}
	if cmd.ProcessState == nil {
		return errors.Join(errors.New("Darwin anchor did not observe selected child status"), waitErr)
	}
	observed, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
	if !ok {
		return errors.New("Darwin anchor selected child status is not a wait status")
	}
	frame := darwinAnchorNotice{Kind: "exited"}
	if observed.Exited() {
		code := observed.ExitStatus()
		frame.ExitCode = &code
	} else if observed.Signaled() {
		frame.ExitSignal = observed.Signal().String()
	} else {
		return errors.New("Darwin anchor did not observe a terminal selected child status")
	}
	return writer.Encode(frame)
}

const darwinAnchorNoticeBytes = 1024

type preparedDarwinAnchor struct {
	anchor    *darwinAnchor
	execution time.Time
	release   *os.File
	status    *os.File
	notices   *bufio.Reader
}

func (p *preparedDarwinAnchor) next() (darwinAnchorNotice, error) {
	var frame darwinAnchorNotice
	line, err := p.notices.ReadSlice('\n')
	if err != nil {
		if len(line) != 0 && errors.Is(err, io.EOF) {
			return frame, io.ErrUnexpectedEOF
		}
		return frame, err
	}
	data := line[:len(line)-1]
	if err = json.Unmarshal(data, &frame); err != nil {
		return darwinAnchorNotice{}, err
	}
	canonical, err := json.Marshal(frame)
	if err != nil || !bytes.Equal(canonical, data) {
		return darwinAnchorNotice{}, errors.New("Darwin anchor sent malformed status")
	}
	switch frame.Kind {
	case "ready", "not_started", "started":
		if frame.ExitCode == nil && frame.ExitSignal == "" {
			return frame, nil
		}
	case "exited":
		if frame.ExitCode != nil && *frame.ExitCode >= 0 && *frame.ExitCode <= 255 && frame.ExitSignal == "" || frame.ExitCode == nil && frame.ExitSignal != "" {
			return frame, nil
		}
	}
	return darwinAnchorNotice{}, errors.New("Darwin anchor sent inconsistent status")
}

// An error after Start still returns the exact owned anchor. The caller must
// settle it according to its live authority. Preparation alone cannot start a
// selected actor and closes the start writer if anything fails.
func prepareDarwinAnchor(cmd *exec.Cmd, req darwinOwnerInvocation) (_ *preparedDarwinAnchor, err error) {
	if cmd == nil || len(cmd.ExtraFiles) != 0 {
		return nil, unix.EINVAL
	}
	if err := req.validate("anchor", os.Getpid()); err != nil {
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
	bootR, bootW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer bootR.Close()
	defer bootW.Close()
	releaseR, releaseW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer releaseR.Close()
	statusR, statusW, err := os.Pipe()
	if err != nil {
		_ = releaseW.Close()
		return nil, err
	}
	defer statusW.Close()
	defer func() {
		if err != nil {
			_ = releaseW.Close()
			_ = statusR.Close()
		}
	}()
	if err = bootW.SetWriteDeadline(execution); err != nil {
		return nil, err
	}
	if err = releaseW.SetWriteDeadline(execution); err != nil {
		return nil, err
	}
	if err = statusR.SetReadDeadline(operation); err != nil {
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{bootR, releaseR, statusW}
	anchor, err := startDarwinAnchor(cmd)
	if err != nil {
		return nil, err
	}
	prepared := &preparedDarwinAnchor{anchor: anchor, execution: execution, release: releaseW, status: statusR, notices: bufio.NewReaderSize(statusR, darwinAnchorNoticeBytes)}
	if err = errors.Join(bootR.Close(), releaseR.Close(), statusW.Close()); err != nil {
		return prepared, err
	}
	n, err := bootW.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err = errors.Join(err, bootW.Close()); err != nil {
		return prepared, err
	}
	frame, err := prepared.next()
	if err != nil {
		return prepared, err
	}
	if frame.Kind != "ready" {
		return prepared, errors.New("Darwin anchor did not acknowledge readiness")
	}
	if err = anchor.authenticate(); err != nil {
		return prepared, err
	}
	return prepared, nil
}

func (p *preparedDarwinAnchor) closeRelease() error {
	f := p.release
	p.release = nil
	if f == nil {
		return nil
	}
	return f.Close()
}

// grant writes at most once. A successful write means execution is possible,
// not known. The caller must independently consume the start notice.
func (p *preparedDarwinAnchor) grant() (possible bool, err error) {
	if p.release == nil {
		return false, unix.EPERM
	}
	defer func() { err = errors.Join(err, p.closeRelease()) }()
	if !time.Now().Before(p.execution) {
		return false, context.DeadlineExceeded
	}
	if _, waitable, err := p.anchor.groupAuthority(); err != nil || waitable {
		return false, errors.Join(errors.New("Darwin anchor lost before start release"), err)
	}
	count, err := p.release.Write([]byte{darwinStartRelease})
	if count != 1 && err == nil {
		err = io.ErrShortWrite
	}
	return count != 0, err
}
