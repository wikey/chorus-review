// Package clientlifecycle owns the finite client's configured MCP child and
// reports its actual resource joins over an attempt-private transport. Its
// observations do not establish the runner's own cleanup or other client graphs.
package clientlifecycle

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

const Protocol = "chorus-review.finite-client-lifecycle.v1"
const MaxFrameBytes = 4096

// Binding associates resource observations with one offered launch. Digests
// describe the actual configuration and argv, not executable eligibility.
type Binding struct {
	Protocol      string `json:"protocol"`
	Nonce         string `json:"nonce"`
	ClientRef     string `json:"client_ref"`
	ConfigSHA256  string `json:"config_sha256"`
	ArgvSHA256    string `json:"argv_sha256"`
	ForwarderShim string `json:"forwarder_shim,omitempty"`
}

func Digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (b Binding) valid() bool {
	_, err := hex.DecodeString(b.Nonce)
	validDigest := func(value string) bool {
		_, err := hex.DecodeString(strings.TrimPrefix(value, "sha256:"))
		return err == nil && strings.HasPrefix(value, "sha256:") && len(value) == 71
	}
	return b.Protocol == Protocol && err == nil && len(b.Nonce) == 32 && b.ClientRef != "" && validDigest(b.ConfigSHA256) && validDigest(b.ArgvSHA256)
}

func Challenge(b Binding) ([]byte, error) {
	raw, err := json.Marshal(b)
	if err != nil || !b.valid() || len(raw) >= MaxFrameBytes {
		return nil, errors.New("invalid lifecycle challenge")
	}
	return append(raw, '\n'), nil
}

type observation struct {
	Binding Binding `json:"binding"`
	Event   string  `json:"event"`
	Joined  bool    `json:"joined"`
}

// Reporter belongs to the finite client's returning body. Finish must follow
// its outer synchronous finalizers. Panic or forced exit supplies no final join.
type Reporter struct {
	binding Binding
	writer  io.WriteCloser
	ready   bool
	invalid bool
}

// OpenInherited uses only the dedicated pipe pair offered at descriptors3/4.
// An ordinary invocation with no offered pair does not acquire other handles.
func OpenInherited() *Reporter {
	for index, fd := range []int{3, 4} {
		var stat syscall.Stat_t
		flags, _, err := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFL, 0)
		if err != 0 || syscall.Fstat(fd, &stat) != nil || stat.Mode&syscall.S_IFMT != syscall.S_IFIFO || int(flags)&syscall.O_ACCMODE != index {
			return nil
		}
	}
	syscall.CloseOnExec(3)
	syscall.CloseOnExec(4)
	reader, writer := os.NewFile(3, "client-lifecycle-challenge"), os.NewFile(4, "client-lifecycle-observations")
	defer reader.Close()
	raw, err := io.ReadAll(io.LimitReader(reader, MaxFrameBytes+1))
	var binding Binding
	if err != nil || len(raw) > MaxFrameBytes || decode(raw, &binding) != nil || !binding.valid() {
		_ = writer.Close()
		return nil
	}
	return &Reporter{binding: binding, writer: writer}
}

func (r *Reporter) BindConfig(raw []byte) {
	if r == nil {
		return
	}
	if r.ready || Digest(raw) != r.binding.ConfigSHA256 {
		r.invalid = true
		return
	}
	r.ready = true
	r.emit("owner_started", true)
}

// NoCommandStarted records the finite body's no-child branch. Its caller
// must return through the outer finalizers without invoking RunCommand.
func (r *Reporter) NoCommandStarted() {
	r.emit("mcp_not_started", true)
}

func (r *Reporter) emit(event string, joined bool) {
	if r == nil || !r.ready || r.invalid {
		return
	}
	raw, err := json.Marshal(observation{Binding: r.binding, Event: event, Joined: joined})
	if err != nil || len(raw) >= MaxFrameBytes {
		r.invalid = true
		return
	}
	raw = append(raw, '\n')
	if n, err := r.writer.Write(raw); err != nil || n != len(raw) {
		r.invalid = true
	}
}

func (r *Reporter) Abandon() {
	if r != nil {
		_ = r.writer.Close()
	}
}

func (r *Reporter) Finish() {
	if r == nil {
		return
	}
	r.emit("owner_returned", true)
	_ = r.writer.Close()
}

func closePipe(file io.Closer) error {
	if file == nil {
		return nil
	}
	err := file.Close()
	if errors.Is(err, os.ErrClosed) {
		return nil
	}
	return err
}

// RunCommand owns the pipes and exactly one Wait. The callback borrows its
// streams and cannot transfer ownership. Protocol failure does not skip joins.
func RunCommand(command string, args []string, stderr io.Writer, reporter *Reporter, exchange func(io.Writer, io.Reader) error) (err error) {
	child := exec.Command(command, args...)
	child.Stderr = stderr
	stdin, err := child.StdinPipe()
	if err != nil {
		reporter.emit("mcp_not_started", true)
		return err
	}
	stdout, err := child.StdoutPipe()
	if err != nil {
		closeErr := closePipe(stdin)
		reporter.emit("mcp_not_started", closeErr == nil)
		return errors.Join(err, closeErr)
	}
	if err = child.Start(); err != nil {
		closeErr := errors.Join(closePipe(stdin), closePipe(stdout))
		reporter.emit("mcp_not_started", closeErr == nil)
		return errors.Join(err, closeErr)
	}
	reporter.emit("mcp_started", true)
	defer func() {
		closeErr := closePipe(stdin)
		reporter.emit("mcp_stdin_closed", closeErr == nil)
		_, drainErr := io.Copy(io.Discard, stdout)
		reporter.emit("mcp_stdout_drained", drainErr == nil)
		waitErr := child.Wait()
		var exitErr *exec.ExitError
		reaped := child.ProcessState != nil && (waitErr == nil || errors.As(waitErr, &exitErr))
		reporter.emit("mcp_reaped", reaped)
		err = errors.Join(err, closeErr, drainErr, waitErr)
	}()
	return exchange(stdin, stdout)
}

type Receipt struct {
	ResourceGraphJoined bool
	MCPStarted          bool
}

// Read accepts one complete ordered resource history and transport EOF. It
// always drains its reader, including malformed input, so its owner can join it.
func Read(reader io.Reader, expected Binding) Receipt {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, MaxFrameBytes), MaxFrameBytes)
	scanner.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if end := bytes.IndexByte(data, '\n'); end >= 0 {
			return end + 1, data[:end], nil
		}
		if atEOF && len(data) != 0 {
			return 0, nil, errors.New("unterminated lifecycle frame")
		}
		return 0, nil, nil
	})
	steps := []string{"owner_started", "mcp_started", "mcp_stdin_closed", "mcp_stdout_drained", "mcp_reaped", "owner_returned"}
	index, invalid := 0, !expected.valid()
	mcpStarted := false
	for scanner.Scan() {
		var event observation
		if invalid || decode(scanner.Bytes(), &event) != nil || event.Binding != expected || !event.Joined || index >= len(steps) {
			invalid = true
			continue
		}
		if index == 1 && event.Event == "mcp_not_started" {
			steps = []string{"owner_started", "mcp_not_started", "owner_returned"}
		}
		if event.Event != steps[index] {
			invalid = true
			continue
		}
		if event.Event == "mcp_started" {
			mcpStarted = true
		}
		index++
	}
	if scanner.Err() != nil {
		invalid = true
	}
	_, drainErr := io.Copy(io.Discard, reader)
	return Receipt{ResourceGraphJoined: !invalid && drainErr == nil && index == len(steps), MCPStarted: mcpStarted}
}

func decode(raw []byte, out any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("extra lifecycle value")
	}
	canonical, err := json.Marshal(out)
	if err != nil || !bytes.Equal(canonical, bytes.TrimSuffix(raw, []byte("\n"))) {
		return errors.New("noncanonical lifecycle value")
	}
	return nil
}
