//go:build darwin && arm64 && cgo

package inference

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	darwinOwnerMode       = "--chorus-private-darwin-attempt-owner"
	darwinAnchorMode      = "--chorus-private-darwin-attempt-anchor"
	darwinObservationName = "darwin-owner-observation.json"
)

// DarwinOwnerBackendLinked is available only with the required native backend.
// The release CLI references it as a compile-time requirement.
func DarwinOwnerBackendLinked() {}

func RunAttemptOwnerPrivateMode(args []string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	switch args[0] {
	case "--chorus-private-attempt-owner-probe":
		return true, 2
	case darwinOwnerMode, darwinAnchorMode:
	default:
		return false, 0
	}
	if len(args) != 2 {
		return true, 2
	}
	wire, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || wire <= 0 {
		return true, 2
	}
	if args[0] == darwinAnchorMode {
		err = serveDarwinAnchor(wire)
	} else {
		err = serveDarwinOwner(wire)
	}
	if err != nil {
		return true, 1
	}
	return true, 0
}

type darwinOwnerReport struct {
	AttemptID     string              `json:"attempt_id"`
	ClientRef     string              `json:"client_ref"`
	Start         string              `json:"start"`
	Exit          *darwinAnchorNotice `json:"exit,omitempty"`
	Trigger       string              `json:"trigger"`
	TimeExceeded  bool                `json:"time_exceeded"`
	GroupSampled  bool                `json:"group_sampled"`
	ScopeBoundary string              `json:"scope_boundary,omitempty"`
	AnchorJoined  bool                `json:"anchor_joined"`
	Backstop      bool                `json:"backstop"`
	Published     bool                `json:"published"`
}

type darwinGroupObservation = NativeOwnerReceipt

func openDarwinOwnerEvidence(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil || stat.Uid != uint32(os.Geteuid()) || stat.Mode&0777 != 0700 {
		_ = unix.Close(fd)
		if err == nil {
			err = unix.EPERM
		}
		return nil, err
	}
	return os.NewFile(uintptr(fd), "attempt evidence"), nil
}

// Publish a raw scoped observation. This is not CleanupComplete and does not
// admit a fact to the run log. Both names are relative to the held directory.
func publishDarwinGroupObservation(dir *os.File, obs darwinGroupObservation, operation time.Time) error {
	if !time.Now().Before(operation) {
		return context.DeadlineExceeded
	}
	content, err := json.Marshal(obs)
	if err != nil {
		return err
	}
	if len(content) > 4096 {
		return errors.New("Darwin group observation is too large")
	}
	const draft = ".darwin-owner-observation.pending"
	dirfd := int(dir.Fd())
	fd, err := unix.Openat(dirfd, draft, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), draft)
	ownsDraft := true
	defer func() {
		_ = f.Close()
		if ownsDraft {
			_ = unix.Unlinkat(dirfd, draft, 0)
		}
	}()
	if n, err := f.Write(content); err != nil {
		return err
	} else if n != len(content) {
		return io.ErrShortWrite
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if !time.Now().Before(operation) {
		return context.DeadlineExceeded
	}
	if err = unix.RenameatxNp(dirfd, draft, dirfd, darwinObservationName, unix.RENAME_EXCL); err != nil {
		return err
	}
	ownsDraft = false
	if err = dir.Sync(); err != nil {
		return err
	}
	if !time.Now().Before(operation) {
		return context.DeadlineExceeded
	}
	return nil
}

// Probe the pipe synchronously at the irreversible start gate. A separate
// watcher consumes it only after release; no child receives the write side.
func darwinLifetimeReady(life *os.File) bool {
	raw, err := life.SyscallConn()
	if err != nil {
		return false
	}
	ready := false
	err = raw.Control(func(fd uintptr) {
		poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, e := unix.Poll(poll, 0)
		ready = e == nil && n == 0
	})
	return err == nil && ready
}

func darwinCloseScope(a *darwinAnchor, operation time.Time, grace time.Duration) (sampleNS int64, joined, backstop bool, boundary string) {
	// Exhaustion never produces an observation. An exact-owned immediate
	// stop is best effort only and adds no wait to the expired operation.
	lateStop := func() (int64, bool, bool, string) {
		return 0, false, a.signalGroup(syscall.SIGKILL) == nil, "fixed operation bound expired"
	}
	var lastSample error
	sample := func() (int64, bool) {
		live, err := a.sample()
		lastSample = err
		if err != nil || live != 0 || !time.Now().Before(operation) {
			return 0, false
		}
		ns, err := darwinMonotonicNS()
		return ns, err == nil
	}
	requestSignal := func(sig syscall.Signal, bound time.Time) error {
		for time.Now().Before(bound) {
			err := a.signalGroup(sig)
			if !errors.Is(err, syscall.EAGAIN) {
				return err
			}
			time.Sleep(min(time.Millisecond, max(0, time.Until(bound))))
		}
		return context.DeadlineExceeded
	}
	join := func(ns int64) (int64, bool, bool, string) {
		err := a.join()
		if a.cmd.ProcessState == nil || !time.Now().Before(operation) {
			return 0, a.cmd.ProcessState != nil, false, fmt.Sprintf("anchor wait unestablished within operation bound: %v", err)
		}
		return ns, true, false, ""
	}
	// Darwin killpg can return EPERM for a still-pinned group with no
	// eligible live members, including an unreaped zombie-only group.
	// Never turn a refused signal into proof or issue a further signal on
	// that path. A fresh sample under retained authority is the only test.
	maySampleAfterRefusal := func(err error) bool {
		return a.authenticated && (errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.EPERM))
	}
	waitSample := func(bound time.Time) (int64, bool) {
		for time.Now().Before(bound) {
			if ns, ok := sample(); ok {
				return ns, true
			}
			if !a.authenticated {
				return 0, false
			}
			time.Sleep(min(time.Millisecond, max(0, time.Until(bound))))
		}
		return 0, false
	}
	if !time.Now().Before(operation) {
		return lateStop()
	}
	if ns, ok := sample(); ok {
		return join(ns)
	}
	if grace > 0 {
		cutoff := time.Now().Add(grace)
		if operation.Before(cutoff) {
			cutoff = operation
		}
		if err := requestSignal(syscall.SIGTERM, cutoff); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			// An empty signal target is not a successful signal or proof
			// of scope. Only a new bounded sample can establish that.
			if maySampleAfterRefusal(err) {
				if ns, ok := waitSample(operation); ok {
					return join(ns)
				}
			}
			return 0, false, false, fmt.Sprintf("owned TERM or following sample unestablished: %v, %v", err, lastSample)
		}
		if ns, ok := waitSample(cutoff); ok {
			return join(ns)
		}
		if !a.authenticated {
			return 0, false, false, fmt.Sprintf("anchor authority unavailable before KILL: %v", lastSample)
		}
	}
	if !time.Now().Before(operation) {
		return lateStop()
	}
	if err := requestSignal(syscall.SIGKILL, operation); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return lateStop()
		}
		if !maySampleAfterRefusal(err) {
			return 0, false, false, fmt.Sprintf("owned KILL unestablished: %v, last sample: %v", err, lastSample)
		}
	}
	if ns, ok := waitSample(operation); ok {
		return join(ns)
	}
	return 0, false, false, fmt.Sprintf("no qualifying sample after owned teardown: %v", lastSample)
}

// A failed preparation never had a writable start release. This fallback
// settles the known direct child only, not any inferred process group.
func darwinJoinUnreleased(a *darwinAnchor, operation time.Time) bool {
	for time.Now().Before(operation) {
		err := a.join()
		if !errors.Is(err, syscall.EAGAIN) {
			return a.cmd.ProcessState != nil
		}
		time.Sleep(min(time.Millisecond, max(0, time.Until(operation))))
	}
	if !a.retired {
		_ = a.cmd.Process.Kill()
	}
	return false
}

type darwinSelectedStatus struct {
	start string
	exit  *darwinAnchorNotice
}

func readDarwinSelected(p *preparedDarwinAnchor) (r darwinSelectedStatus) {
	r.start = "unknown"
	first, err := p.next()
	if err != nil {
		return r
	}
	if first.Kind == "not_started" {
		r.start = "not_started"
		return r
	}
	if first.Kind != "started" {
		return r
	}
	r.start = "started"
	last, err := p.next()
	if err == nil && last.Kind == "exited" {
		r.exit = &last
	}
	return r
}

func serveDarwinOwner(wireOp int64) error {
	operation, err := darwinLocalDeadline(wireOp)
	if err != nil {
		return err
	}
	parent := os.Getppid()
	if parent <= 1 || syscall.Getpgrp() != os.Getpid() {
		return errors.New("Darwin owner requires its own process group and immediate controller")
	}
	life, err := takeDarwinOwnerPipe(3, "controller lifetime", false, true)
	if err != nil {
		return err
	}
	defer life.Close()
	boot, err := takeDarwinOwnerPipe(4, "owner invocation", false, true)
	if err != nil {
		return err
	}
	defer boot.Close()
	status, err := takeDarwinOwnerPipe(5, "owner status", true, true)
	if err != nil {
		return err
	}
	defer status.Close()
	release, err := takeDarwinOwnerPipe(6, "controller start release", false, true)
	if err != nil {
		return err
	}
	defer release.Close()
	if err = life.SetReadDeadline(operation); err != nil {
		return err
	}
	if err = boot.SetReadDeadline(operation); err != nil {
		return err
	}
	if err = status.SetWriteDeadline(operation); err != nil {
		return err
	}
	req, err := readDarwinOwnerInvocation(boot, "owner", parent)
	if err != nil {
		return err
	}
	if req.OperationNS != wireOp || os.Getppid() != parent {
		return errors.New("Darwin owner has mismatched operation or controller")
	}
	if err = boot.Close(); err != nil {
		return err
	}
	dir, err := openDarwinOwnerEvidence(req.EvidenceDir)
	if err != nil {
		return err
	}
	defer dir.Close()
	report := darwinOwnerReport{AttemptID: req.AttemptID, ClientRef: req.ClientRef, Start: "not_started", Trigger: "start_refused"}
	execution, boundErr := darwinLocalDeadline(req.ExecutionNS)
	if boundErr == nil {
		if operation.Before(execution) {
			execution = operation
		}
		if err = release.SetReadDeadline(execution); err != nil {
			return err
		}
		var gate [2]byte
		n, readErr := io.ReadFull(release, gate[:])
		if err = release.Close(); err != nil {
			return err
		}
		switch {
		case !darwinLifetimeReady(life):
			report.Trigger = "controller_eof"
		case !time.Now().Before(execution):
			report.TimeExceeded = true
		case n == 1 && gate[0] == darwinStartRelease && errors.Is(readErr, io.ErrUnexpectedEOF) && os.Getppid() == parent:
			report = runDarwinOwner(req, life, dir, operation)
		}
	} else if errors.Is(boundErr, context.DeadlineExceeded) {
		report.TimeExceeded = true
	} else {
		return boundErr
	}
	err = json.NewEncoder(status).Encode(report)
	if errors.Is(err, syscall.EPIPE) && report.Trigger == "controller_eof" {
		return nil
	}
	return err
}

func runDarwinOwner(req darwinOwnerInvocation, life, evidence *os.File, operation time.Time) darwinOwnerReport {
	r := darwinOwnerReport{AttemptID: req.AttemptID, ClientRef: req.ClientRef, Start: "not_started", Trigger: "owner_preparation_refused"}
	execution, err := darwinLocalDeadline(req.ExecutionNS)
	if err != nil {
		r.TimeExceeded = errors.Is(err, context.DeadlineExceeded)
		return r
	}
	if execution.After(operation) {
		execution = operation
	}
	if !darwinLifetimeReady(life) {
		r.Trigger = "controller_eof"
		return r
	}
	self, err := os.Executable()
	if err != nil {
		return r
	}
	cmd := exec.Command(self, darwinAnchorMode, strconv.FormatInt(req.OperationNS, 10))
	if req.Binding != nil {
		cmd.Env = []string{}
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	anchorReq := req
	anchorReq.Role, anchorReq.SenderPID, anchorReq.EvidenceDir, anchorReq.Binding = "anchor", os.Getpid(), "", nil
	p, prepErr := prepareDarwinAnchor(cmd, anchorReq)
	// No I/O side remains open in the owner after ownership is transferred.
	streamErr := releaseDarwinForwardedStdio()
	if p == nil {
		return r
	}
	defer p.status.Close()
	defer p.closeRelease()
	if prepErr != nil || streamErr != nil || !darwinLifetimeReady(life) {
		if prepErr == nil && streamErr == nil {
			r.Trigger = "controller_eof"
		}
		_ = p.closeRelease()
		r.AnchorJoined = darwinJoinUnreleased(p.anchor, operation)
		return r
	}
	possible, grantErr := p.grant()
	if !possible {
		r.TimeExceeded = errors.Is(grantErr, context.DeadlineExceeded)
		r.AnchorJoined = darwinJoinUnreleased(p.anchor, operation)
		return r
	}
	r.Start = "unknown"
	selected := make(chan darwinSelectedStatus, 1)
	go func() { selected <- readDarwinSelected(p) }()
	loss := make(chan error, 1)
	go func() {
		var b [1]byte
		n, err := life.Read(b[:])
		if n != 0 {
			err = errors.New("unexpected controller lifetime data")
		}
		loss <- err
	}()
	expiry := time.NewTimer(max(0, time.Until(execution)))
	defer expiry.Stop()
	var observed darwinSelectedStatus
	var consumed bool
	if grantErr != nil {
		r.Trigger = "start_release_uncertain"
	} else {
		select {
		case err := <-loss:
			switch {
			case errors.Is(err, io.EOF):
				r.Trigger = "controller_eof"
			case errors.Is(err, os.ErrDeadlineExceeded):
				r.Trigger = "execution_deadline"
				r.TimeExceeded = true
			default:
				r.Trigger = "controller_channel_failed"
			}
		case <-expiry.C:
			r.Trigger = "execution_deadline"
			r.TimeExceeded = true
		case observed = <-selected:
			consumed = true
			switch {
			case observed.exit != nil:
				r.Trigger = "selected_exit"
			case observed.start == "not_started":
				r.Trigger = "start_refused"
			default:
				r.Trigger = "anchor_status_lost"
			}
		}
	}
	// The lifetime watcher does not extend the operation after a terminal cut.
	_ = life.Close()
	ns, joined, backstop, boundary := darwinCloseScope(p.anchor, operation, time.Duration(req.GraceNS))
	r.AnchorJoined, r.Backstop, r.GroupSampled, r.ScopeBoundary = joined, backstop, ns != 0, boundary
	if !consumed && time.Now().Before(operation) {
		deadline := time.NewTimer(time.Until(operation))
		defer deadline.Stop()
		select {
		case observed = <-selected:
			consumed = true
		case <-deadline.C:
		}
	}
	if consumed {
		r.Start, r.Exit = observed.start, observed.exit
	}
	if r.GroupSampled && r.Start == "started" {
		observation := darwinGroupObservation{Kind: "darwin_owned_group_point_in_time_v1", AttemptID: r.AttemptID, ClientRef: r.ClientRef, Trigger: r.Trigger, NonGroup: "unknown", SampleNS: ns}
		if req.Binding != nil {
			observation.Kind = nativeOwnerScopedReceiptV2
			observation.Binding = req.Binding
		}
		r.Published = publishDarwinGroupObservation(evidence, observation, operation) == nil
	}
	return r
}
