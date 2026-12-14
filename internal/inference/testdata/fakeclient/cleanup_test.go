//go:build linux || darwin

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSubmitJoinsOwnedServer(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                   string
		failAt, requests, exit int
		skip, twice, preinit   bool
		want                   string
	}{
		{name: "pre_initialize_failure", requests: 0, preinit: true, want: "controlled pre-initialize protocol failure"},
		{name: "initialize_eof", failAt: 1, requests: 1, want: "no response to initialize"},
		{name: "submit_eof", failAt: 2, requests: 2, want: "no response to tools/call"},
		{name: "duplicate_eof", failAt: 3, requests: 3, twice: true, want: "no response to tools/call"},
		{name: "submit_write_error", failAt: -1, requests: 1, want: "broken pipe"},
		{name: "duplicate_write_error", failAt: -2, requests: 2, twice: true, want: "broken pipe"},
		{name: "protocol_and_wait_error", failAt: 1, requests: 1, exit: 9, want: "no response to initialize"},
		{name: "normal", requests: 2},
		{name: "no_submission", requests: 1, skip: true},
		{name: "duplicate", requests: 3, twice: true},
		{name: "wait_error", requests: 2, exit: 9, want: "exit status 9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CHORUS_FIXTURE_SKIP_SUBMIT", "")
			t.Setenv("CHORUS_FIXTURE_SUBMIT_TWICE", "")
			t.Setenv("CHORUS_FIXTURE_FAIL_BEFORE_INITIALIZE", "")
			if tc.preinit {
				t.Setenv("CHORUS_FIXTURE_FAIL_BEFORE_INITIALIZE", "1")
			}
			if tc.skip {
				t.Setenv("CHORUS_FIXTURE_SKIP_SUBMIT", "1")
			}
			if tc.twice {
				t.Setenv("CHORUS_FIXTURE_SUBMIT_TWICE", "1")
			}
			root := t.TempDir()
			config, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"chorus": map[string]any{
				"command": executable,
				"args":    []string{"-test.run=^TestSubmitOwnedServerProcess$", "--", root, strconv.Itoa(tc.failAt), strconv.Itoa(tc.requests), strconv.Itoa(tc.exit)},
			}}})
			if err != nil {
				t.Fatal(err)
			}
			configPath := filepath.Join(root, "mcp.json")
			if err := os.WriteFile(configPath, config, 0600); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			answer := "finite"
			if tc.failAt < 0 {
				answer = strings.Repeat("finite", 1<<18)
			}
			go func() { done <- submit(configPath, map[string]string{"answer": answer}) }()
			pid := 0
			returned := false
			var result error
			// Release only this explicitly owned helper. If the old submit path
			// returned without Wait, reap its exact child here after release.
			defer func() {
				if err := os.WriteFile(filepath.Join(root, "release"), nil, 0600); err != nil {
					t.Error(err)
				}
				if !returned {
					result = <-done
					returned = true
				}
				if pid > 0 {
					live, exitedAndReaped, err := observeFixtureChild(pid)
					if !errors.Is(err, syscall.ECHILD) {
						t.Errorf("submit did not reap its owned server: observer=%v live=%t reaped=%t", err, live, exitedAndReaped)
						if err == nil && !exitedAndReaped {
							var status syscall.WaitStatus
							_, waitErr := syscall.Wait4(pid, &status, 0, nil)
							if waitErr != nil {
								t.Errorf("reap exact test child: %v", waitErr)
							}
						}
					}
				}
			}()
			deadline := time.Now().Add(5 * time.Second)
			for pid == 0 && time.Now().Before(deadline) {
				if raw, err := os.ReadFile(filepath.Join(root, "ready")); err == nil {
					pid, _ = strconv.Atoi(string(raw))
				}
				if pid == 0 {
					time.Sleep(time.Millisecond)
				}
			}
			if pid <= 0 {
				t.Fatal("owned server did not reach its held output-closed boundary")
			}
			if live, _, err := observeFixtureChild(pid); err != nil || !live {
				t.Fatalf("held helper is not this process's live child: %v", err)
			}
			for {
				select {
				case result = <-done:
					returned = true
					t.Errorf("submit returned before owned server join: %v", result)
				default:
				}
				if returned {
					break
				}
				if _, err := os.Stat(filepath.Join(root, "stdin-closed")); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Error("submit did not close owned server stdin")
					break
				}
				time.Sleep(time.Millisecond)
			}
			if err := os.WriteFile(filepath.Join(root, "release"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			if !returned {
				result = <-done
				returned = true
			}
			if tc.want == "" && result != nil || tc.want != "" && (result == nil || !strings.Contains(result.Error(), tc.want)) {
				t.Errorf("submit error=%v, want %q", result, tc.want)
			}
			if tc.name == "protocol_and_wait_error" && (result == nil || !strings.Contains(result.Error(), "exit status 9")) {
				t.Errorf("owned wait error lost behind protocol failure: %v", result)
			}
		})
	}
}

func TestSubmitOwnedServerProcess(t *testing.T) {
	index := -1
	for i, arg := range os.Args {
		if arg == "--" {
			index = i + 1
			break
		}
	}
	if index < 0 {
		t.Skip("owned server subprocess only")
	}
	if len(os.Args)-index != 4 {
		os.Exit(90)
	}
	root := os.Args[index]
	failAt, _ := strconv.Atoi(os.Args[index+1])
	requests, _ := strconv.Atoi(os.Args[index+2])
	exit, _ := strconv.Atoi(os.Args[index+3])
	// A finite test-only fallback bounds broken parent cleanup; it is not
	// product timeout, escalation, or completion authority.
	go func() { time.Sleep(30 * time.Second); os.Exit(91) }()
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64<<10), 32<<20)
	for i := 1; i <= requests; i++ {
		if !scanner.Scan() {
			os.Exit(92)
		}
		var request struct {
			ID int `json:"id"`
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil || request.ID != i {
			os.Exit(93)
		}
		if i == failAt {
			break
		}
		if i == -failAt {
			_ = os.Stdin.Close()
		}
		fmt.Fprintf(os.Stdout, "{\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":{}}\n", i)
		if i == -failAt {
			break
		}
	}
	_ = os.Stdout.Close()
	if err := os.WriteFile(filepath.Join(root, "ready"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		os.Exit(94)
	}
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		_ = os.WriteFile(filepath.Join(root, "stdin-closed"), nil, 0600)
	}()
	for {
		if _, err := os.Stat(filepath.Join(root, "release")); err == nil {
			os.Exit(exit)
		}
		time.Sleep(time.Millisecond)
	}
}
