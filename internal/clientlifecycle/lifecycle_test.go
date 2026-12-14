package clientlifecycle

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strings"
	"testing"
)

type testWriter struct {
	bytes.Buffer
	closed bool
}

func (w *testWriter) Close() error { w.closed = true; return nil }

func testBinding() Binding {
	return Binding{Protocol: Protocol, Nonce: strings.Repeat("a", 32), ClientRef: "finite", ConfigSHA256: Digest([]byte("configuration")), ArgvSHA256: Digest([]byte("argv"))}
}

func successfulTestCommand(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("true")
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func observedCommand(t *testing.T, command string, args []string, exchange func(io.Writer, io.Reader) error) ([]byte, error) {
	t.Helper()
	writer := &testWriter{}
	reporter := &Reporter{binding: testBinding(), writer: writer}
	reporter.BindConfig([]byte("configuration"))
	err := RunCommand(command, args, io.Discard, reporter, exchange)
	reporter.Finish()
	if !writer.closed {
		t.Fatal("client observation transport not closed")
	}
	return append([]byte(nil), writer.Bytes()...), err
}

func TestResourceOperations(t *testing.T) {
	t.Run("ordinary owned child", func(t *testing.T) {
		raw, err := observedCommand(t, "/bin/cat", nil, func(writer io.Writer, reader io.Reader) error {
			if _, err := io.WriteString(writer, "finite\n"); err != nil {
				return err
			}
			out := make([]byte, 7)
			_, err := io.ReadFull(reader, out)
			if string(out) != "finite\n" {
				t.Errorf("child exchange=%q", out)
			}
			return err
		})
		receipt := Read(bytes.NewReader(raw), testBinding())
		if err != nil || !receipt.ResourceGraphJoined || !receipt.MCPStarted {
			t.Fatalf("owned joins missing: %v %s", err, raw)
		}
	})
	t.Run("protocol and reaped nonzero child", func(t *testing.T) {
		primary := errors.New("controlled protocol failure")
		raw, err := observedCommand(t, "/bin/sh", []string{"-c", "exit 9"}, func(io.Writer, io.Reader) error { return primary })
		if !errors.Is(err, primary) || !strings.Contains(err.Error(), "exit status 9") || !Read(bytes.NewReader(raw), testBinding()).ResourceGraphJoined {
			t.Fatalf("physical join and semantic error conflated: %v %s", err, raw)
		}
	})
	t.Run("no child started", func(t *testing.T) {
		raw, err := observedCommand(t, "/no/such/lifecycle-client", nil, func(io.Writer, io.Reader) error { t.Error("failed start called exchange"); return nil })
		receipt := Read(bytes.NewReader(raw), testBinding())
		if err == nil || !receipt.ResourceGraphJoined || receipt.MCPStarted {
			t.Fatalf("owned failed-start cleanup missing: %v %s", err, raw)
		}
	})
	t.Run("actual configuration mismatch", func(t *testing.T) {
		writer := &testWriter{}
		r := &Reporter{binding: testBinding(), writer: writer}
		r.BindConfig([]byte("changed configuration"))
		if err := RunCommand(successfulTestCommand(t), nil, io.Discard, r, func(io.Writer, io.Reader) error { return nil }); err != nil {
			t.Fatal(err)
		}
		r.Finish()
		if Read(bytes.NewReader(writer.Bytes()), testBinding()).ResourceGraphJoined || !writer.closed {
			t.Fatal("foreign config manufactured a join")
		}
	})
}

func TestNoCommandResourceSequence(t *testing.T) {
	for _, mode := range []string{"return", "repeat", "then-start"} {
		t.Run(mode, func(t *testing.T) {
			writer := &testWriter{}
			reporter := &Reporter{binding: testBinding(), writer: writer}
			reporter.BindConfig([]byte("configuration"))
			reporter.NoCommandStarted()
			if Read(bytes.NewReader(writer.Bytes()), testBinding()).ResourceGraphJoined {
				t.Fatal("no-command event replaced outer return and EOF")
			}
			if mode == "repeat" {
				reporter.NoCommandStarted()
			}
			if mode == "then-start" {
				if err := RunCommand(successfulTestCommand(t), nil, io.Discard, reporter, func(io.Writer, io.Reader) error { return nil }); err != nil {
					t.Fatal(err)
				}
			}
			reporter.Finish()
			receipt := Read(bytes.NewReader(writer.Bytes()), testBinding())
			if receipt.ResourceGraphJoined != (mode == "return") || receipt.MCPStarted || !writer.closed {
				t.Fatal("contradictory no-command history was accepted", receipt)
			}
		})
	}
}

func TestResourceSequenceRefusals(t *testing.T) {
	raw, err := observedCommand(t, successfulTestCommand(t), nil, func(io.Writer, io.Reader) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSuffix(raw, []byte("\n")), []byte("\n"))
	if len(lines) != 6 || !Read(bytes.NewReader(raw), testBinding()).ResourceGraphJoined {
		t.Fatal("positive transcript unavailable")
	}
	mutate := func(index int, change func(*observation)) []byte {
		copyLines := append([][]byte(nil), lines...)
		var value observation
		if err := json.Unmarshal(lines[index], &value); err != nil {
			t.Fatal(err)
		}
		change(&value)
		copyLines[index], _ = json.Marshal(value)
		return append(bytes.Join(copyLines, []byte("\n")), '\n')
	}
	cases := map[string][]byte{
		"missing":              nil,
		"asserted complete":    []byte("{\"complete\":true}\n"),
		"missing owner return": append(bytes.Join(lines[:5], []byte("\n")), '\n'),
		"missing reap":         append(bytes.Join(append(append([][]byte(nil), lines[:4]...), lines[5]), []byte("\n")), '\n'),
		"repeated resource":    append(append([]byte(nil), raw...), append(lines[4], '\n')...),
		"foreign nonce":        mutate(2, func(o *observation) { o.Binding.Nonce = strings.Repeat("b", 32) }),
		"foreign client":       mutate(2, func(o *observation) { o.Binding.ClientRef = "other" }),
		"foreign config":       mutate(2, func(o *observation) { o.Binding.ConfigSHA256 = Digest([]byte("other")) }),
		"foreign argv":         mutate(2, func(o *observation) { o.Binding.ArgvSHA256 = Digest([]byte("other argv")) }),
		"foreign module":       mutate(2, func(o *observation) { o.Binding.ForwarderShim = "/other/module.mjs" }),
		"unsupported protocol": mutate(2, func(o *observation) { o.Binding.Protocol = "other" }),
		"failed close":         mutate(2, func(o *observation) { o.Joined = false }),
		"failed drain":         mutate(3, func(o *observation) { o.Joined = false }),
		"failed reap":          mutate(4, func(o *observation) { o.Joined = false }),
		"out of order":         mutate(2, func(o *observation) { o.Event = "mcp_reaped" }),
		"unknown resource":     mutate(4, func(o *observation) { o.Event = "other_reaped" }),
		"oversized":            []byte(strings.Repeat("x", MaxFrameBytes+1) + "\n" + string(raw)),
		"truncated value":      raw[:len(raw)-4],
		"unterminated frame":   raw[:len(raw)-1],
		"extra value":          append(append([]byte(nil), raw...), []byte("{}\n")...),
		"duplicate key":        bytes.Replace(raw, []byte(`"event":"owner_started"`), []byte(`"event":"owner_started","event":"owner_started"`), 1),
		"unknown field":        bytes.Replace(raw, []byte(`"joined":true`), []byte(`"joined":true,"unknown":true`), 1),
	}
	for name, bad := range cases {
		t.Run(name, func(t *testing.T) {
			reader := bytes.NewReader(bad)
			if Read(reader, testBinding()).ResourceGraphJoined {
				t.Fatal("invalid resource sequence accepted")
			}
			if reader.Len() != 0 {
				t.Fatal("malformed transport was not drained")
			}
		})
	}
}

func TestResourceTransportEOF(t *testing.T) {
	raw, err := observedCommand(t, successfulTestCommand(t), nil, func(io.Writer, io.Reader) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	reader, writer := io.Pipe()
	done := make(chan Receipt, 1)
	go func() { done <- Read(reader, testBinding()) }()
	if _, err := writer.Write(raw); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		t.Fatal("resource frames manufactured transport EOF")
	default:
	}
	_ = writer.Close()
	if !(<-done).ResourceGraphJoined {
		t.Fatal("closed complete transport lost its joins")
	}
	_ = reader.Close()
}

func TestChallengeBounds(t *testing.T) {
	valid := testBinding()
	if _, err := Challenge(valid); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Binding){
		func(b *Binding) { b.Protocol = "other" },
		func(b *Binding) { b.Nonce = "bad" },
		func(b *Binding) { b.ClientRef = "" },
		func(b *Binding) { b.ClientRef = strings.Repeat("x", MaxFrameBytes) },
		func(b *Binding) { b.ConfigSHA256 = "sha256:" + strings.Repeat("z", 64) },
		func(b *Binding) { b.ArgvSHA256 = "bad" },
	} {
		bad := valid
		change(&bad)
		if _, err := Challenge(bad); err == nil {
			t.Fatal("invalid challenge accepted")
		}
	}
}
