//go:build linux

package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSC006DerivedOperationsMakeNoPostCaptureInputOpens(t *testing.T) {
	assertNoPostCaptureInputOpens(t, "TestDerivedOperationsUseOnlyRelocatedLiveOrVerifiedArchiveLocator", []string{
		"review-bundle.yaml", "config-home", "input", "storage", "unrelated-home", "unrelated-config", "unrelated-data",
		"obsolete-bundle-root", "obsolete-executable-bundle", "operation-cwd/config/config.yaml", "operation-cwd/state.yaml",
	})
}

func assertNoPostCaptureInputOpens(t *testing.T, target string, forbidden []string) {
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
	ambientConfig := filepath.Join(root, "unrelated-config", "chorus-review")
	if err := os.MkdirAll(ambientConfig, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ambientConfig, "config.yaml"), []byte("ambient rediscovery canary\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(strace, "-f", "-qq", "-s", "4096", "-e", "trace=open,openat,openat2,execve", "-o", tracePath, os.Args[0], "-test.run=^"+target+"$", "-test.count=1")
	command.Env = append(os.Environ(), "CHORUS_SC006_TRACE_ROOT="+root, "CHORUS_SC006_TRACE_MARKER="+marker)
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
	captureMarker := marker + ".capture-complete"
	markerOffset := bytes.LastIndex(trace, []byte(captureMarker))
	if markerOffset < 0 {
		t.Fatal("capture-complete marker was not observed in the open trace")
	}
	lineEnd := bytes.IndexByte(trace[markerOffset:], '\n')
	if lineEnd < 0 {
		t.Fatal("post-capture marker trace is incomplete")
	}
	postCapture := string(trace[markerOffset+lineEnd+1:])
	for _, line := range strings.Split(postCapture, "\n") {
		if !traceOpenLine(line) {
			continue
		}
		for _, relative := range forbidden {
			absolute := filepath.Join(root, relative)
			if strings.Contains(line, absolute) || strings.Contains(line, `"`+relative) {
				t.Fatalf("post-capture operation reopened deleted live input %q: %s", relative, line)
			}
		}
	}
	archiveMarker := marker + ".archive-relocated"
	archiveOffset := bytes.LastIndex(trace, []byte(archiveMarker))
	if archiveOffset < 0 {
		t.Fatal("post-archive-relocation marker was not observed in the open trace")
	}
	lineEnd = bytes.IndexByte(trace[archiveOffset:], '\n')
	if lineEnd < 0 {
		t.Fatal("post-archive-relocation marker trace is incomplete")
	}
	obsoleteBytes, err := os.ReadFile(marker + ".obsolete-paths")
	if err != nil {
		t.Fatal(err)
	}
	postArchive := string(trace[archiveOffset+lineEnd+1:])
	for _, obsolete := range strings.Split(strings.TrimSpace(string(obsoleteBytes)), "\n") {
		for _, line := range strings.Split(postArchive, "\n") {
			if traceOpenLine(line) && strings.Contains(line, `"`+obsolete) {
				t.Fatalf("archive operation reopened obsolete locator %q: %s", obsolete, line)
			}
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
