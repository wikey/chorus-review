//go:build linux

package run

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSC006FallbackAndRecoveryMakeNoPostCaptureInputOpens(t *testing.T) {
	for _, target := range []string{
		"TestFallbackContinuationCapturesUncommittedSuccessorInOriginalSlot",
		"TestGroupingRecoveryAdmitsOneExactOperatorResponseWithoutProviderAttribution",
	} {
		t.Run(target, func(t *testing.T) {
			assertNoPostCaptureInputOpens(t, target)
		})
	}
}

func TestSourceIntakeInitialOpenTrace(t *testing.T) {
	if os.Getenv("CHORUS_SC006_OUTER_TRACE") == "1" {
		t.Skip("run the initial intake witness outside the suite-wide trace")
	}
	strace, err := exec.LookPath("strace")
	if err != nil {
		if os.Getenv("CHORUS_REQUIRE_OPEN_TRACE") == "1" {
			t.Fatal("strace is required for intake evidence")
		}
		t.Skip("strace is unavailable")
	}
	root := t.TempDir()
	tracePath := filepath.Join(root, "opens.trace")
	marker := filepath.Join(root, "sing-entry.paths")
	cmd := exec.Command(strace, "-f", "-qq", "-s", "4096", "-e", "trace=open,openat,openat2,execve", "-o", tracePath, os.Args[0], "-test.run=^TestSourceIntakeExactMaximaSing$", "-test.count=1")
	cmd.Env = append(os.Environ(), "CHORUS_SOURCE_INTAKE_TRACE_PATHS="+marker)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("traced Sing: %v\n%s", err, output)
	}
	trace, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatal(err)
	}
	assertNoProviderExec(t, trace)
	paths, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	targets := strings.Split(strings.TrimSuffix(string(paths), "\n"), "\n")
	if len(targets) != 2 || targets[0] == targets[1] {
		t.Fatalf("invalid scoped trace paths: %q", paths)
	}
	counts := map[string]int{}
	started := false
	for _, line := range strings.Split(string(trace), "\n") {
		if !traceOpenLine(line) {
			continue
		}
		if strings.Contains(line, `"`+marker+`"`) {
			started = true
			continue
		}
		if !started {
			continue
		}
		for _, path := range targets {
			if strings.Contains(line, `"`+path+`"`) {
				counts[path]++
			}
		}
	}
	for _, path := range targets {
		if !started || counts[path] != 1 {
			t.Fatalf("after Sing-entry marker %s, %s opened %d times, want one", marker, path, counts[path])
		}
	}
}

func assertNoPostCaptureInputOpens(t *testing.T, target string) {
	t.Helper()
	if os.Getenv("CHORUS_SC006_OUTER_TRACE") == "1" {
		t.Skip("the offline gate runs SC-006 open witnesses outside its suite-wide trace")
	}
	strace, err := exec.LookPath("strace")
	if err != nil {
		if os.Getenv("CHORUS_REQUIRE_OPEN_TRACE") == "1" {
			t.Fatal("strace is required for SC-006 acceptance evidence")
		}
		t.Skip("strace is unavailable")
	}
	root := filepath.Join(t.TempDir(), "captured-run")
	marker := filepath.Join(root, "post-capture.marker")
	tracePath := filepath.Join(t.TempDir(), "opens.trace")
	ambientConfig := filepath.Join(root, "ambient-config", "chorus-review")
	if err := os.MkdirAll(ambientConfig, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ambientConfig, "config.yaml"), []byte("ambient rediscovery canary\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(strace, "-f", "-qq", "-s", "4096", "-e", "trace=open,openat,openat2,execve", "-o", tracePath, os.Args[0], "-test.run=^"+target+"$", "-test.count=1")
	// The traced journey overrides HOME; pin the shared Go caches so the inner
	// fixture-CLI build resolves modules from the same offline cache instead of
	// the empty ambient home.
	caches := exec.Command("go", "env", "GOPATH", "GOMODCACHE", "GOCACHE")
	cacheOut, cacheErr := caches.Output()
	cacheFields := strings.Fields(string(cacheOut))
	if cacheErr != nil || len(cacheFields) != 3 {
		t.Fatalf("traced journey cannot pin shared Go caches: %v (%s)", cacheErr, cacheOut)
	}
	command.Env = append(os.Environ(), "CHORUS_SC006_TRACE_ROOT="+root, "CHORUS_SC006_TRACE_MARKER="+marker, "HOME="+filepath.Join(root, "ambient-home"), "XDG_CONFIG_HOME="+filepath.Join(root, "ambient-config"), "XDG_DATA_HOME="+filepath.Join(root, "ambient-data"), "GOPATH="+cacheFields[0], "GOMODCACHE="+cacheFields[1], "GOCACHE="+cacheFields[2])
	if output, runErr := command.CombinedOutput(); runErr != nil {
		t.Fatalf("traced acceptance journey failed: %v\n%s", runErr, output)
	}
	trace, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, canary := range filepath.SplitList(os.Getenv("CHORUS_CREDENTIAL_CANARIES")) {
		if canary != "" && traceOpenedPath(trace, canary) {
			t.Fatalf("traced acceptance journey opened credential canary %q", canary)
		}
	}
	assertNoProviderExec(t, trace)
	markerOffset := bytes.LastIndex(trace, []byte(marker))
	if markerOffset < 0 {
		t.Fatal("post-capture marker was not observed in the open trace")
	}
	lineEnd := bytes.IndexByte(trace[markerOffset:], '\n')
	if lineEnd < 0 {
		t.Fatal("post-capture marker trace is incomplete")
	}
	postCapture := string(trace[markerOffset+lineEnd+1:])
	for _, line := range strings.Split(postCapture, "\n") {
		if strings.Contains(line, "open") && (strings.Contains(line, filepath.Join(root, "input")) || strings.Contains(line, filepath.Join(root, "ambient-home")) || strings.Contains(line, filepath.Join(root, "ambient-config")) || strings.Contains(line, filepath.Join(root, "ambient-data")) || strings.Contains(line, `"input`)) {
			t.Fatalf("post-capture operation reopened deleted live input: %s", line)
		}
	}
}

func traceOpenedPath(trace []byte, path string) bool {
	quoted := `"` + path + `"`
	for _, line := range strings.Split(string(trace), "\n") {
		if traceOpenLine(line) && strings.Contains(line, quoted) {
			return true
		}
	}
	return false
}

func traceOpenLine(line string) bool {
	return strings.Contains(line, "open(") || strings.Contains(line, "openat(") || strings.Contains(line, "openat2(")
}

func assertNoProviderExec(t *testing.T, trace []byte) {
	t.Helper()
	providers := map[string]bool{"claude": true, "claude-code": true, "codex": true, "aider": true, "pi": true, "ollama": true, "openai": true, "anthropic": true, "gemini": true, "opencode": true}
	for _, line := range strings.Split(string(trace), "\n") {
		start := strings.Index(line, `execve("`)
		if start < 0 {
			continue
		}
		executable := line[start+len(`execve("`):]
		if end := strings.IndexByte(executable, '"'); end >= 0 && providers[filepath.Base(executable[:end])] {
			t.Fatalf("traced acceptance journey launched provider-capable executable: %s", line)
		}
	}
}
