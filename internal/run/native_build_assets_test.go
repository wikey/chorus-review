package run

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

var runTestRuntimeEnvironmentNames = []string{
	"CHORUS_FIXTURE_BALLOT_AMENDMENT_COUNT",
	"CHORUS_FIXTURE_BALLOT_CONSENSUS",
	"CHORUS_FIXTURE_BALLOT_COUNTS_TASK",
	"CHORUS_FIXTURE_BALLOT_EFFORT_COUNT",
	"CHORUS_FIXTURE_CAPTURE_DIR",
	"CHORUS_FIXTURE_CONCURRENCY_DELAY_MS",
	"CHORUS_FIXTURE_CONCURRENCY_DIR",
	"CHORUS_FIXTURE_CONCURRENCY_TASK_PREFIX",
	"CHORUS_FIXTURE_COOPERATIVE_DELAY",
	"CHORUS_FIXTURE_COOPERATIVE_HOLD",
	"CHORUS_FIXTURE_COUNT_FILE",
	"CHORUS_FIXTURE_DELAY_TASK",
	"CHORUS_FIXTURE_DUPLICATE_NAME_BYTES",
	"CHORUS_FIXTURE_DUPLICATE_NAME_TASK",
	"CHORUS_FIXTURE_EMPTY_TASK",
	"CHORUS_FIXTURE_EXIT_AFTER_SUBMIT",
	"CHORUS_FIXTURE_FAIL_BEFORE_INITIALIZE",
	"CHORUS_FIXTURE_HANG_NO_SERVER",
	"CHORUS_FIXTURE_INVALID_TASK",
	"CHORUS_FIXTURE_INVALID_TASKS",
	"CHORUS_FIXTURE_MALFORM_PREFIX",
	"CHORUS_FIXTURE_MALFORM_TASK",
	"CHORUS_FIXTURE_MALFORM_TASKS",
	"CHORUS_FIXTURE_MALFORM_WHEN_FILE",
	"CHORUS_FIXTURE_MODE",
	"CHORUS_FIXTURE_PARALLEL_DIR",
	"CHORUS_FIXTURE_PARALLEL_TASK_PREFIX",
	"CHORUS_FIXTURE_PRODUCTION_SHAPE",
	"CHORUS_FIXTURE_RESPONSES",
	"CHORUS_FIXTURE_SEMANTIC_BAD_TASK",
	"CHORUS_FIXTURE_SEMANTIC_BAD_TASKS",
	"CHORUS_FIXTURE_SKIP_SUBMIT",
	"CHORUS_FIXTURE_SUBMIT_TWICE",
	"CHORUS_FIXTURE_TERM_READY_FILE",
	"CHORUS_FIXTURE_THREE_QUESTIONS_TASK",
	"CHORUS_FIXTURE_WAIT_TERM_BEFORE_INITIALIZE",
}

var runTestParentInputEnvironmentNames = []string{
	"CHORUS_TEST_GENERATED_OPTIONS_CONTROLS",
	"CHORUS_TEST_OPTIONS_ACCEPT",
	"CHORUS_TEST_OPTIONS_CROSS",
	"CHORUS_TEST_OPTIONS_HELD_CAP",
	"CHORUS_TEST_OPTIONS_INPUT",
	"CHORUS_TEST_OPTIONS_RUN",
}

type runTestBuildAsset struct {
	path   string
	mode   os.FileMode
	digest [32]byte
}

var runTestBuildAssets struct {
	sync.Mutex
	root           string
	goTool         string
	compilerPATH   string
	compilerGOROOT string
	dir            string
	entries        map[[32]byte]runTestBuildAsset
}

// Only compiler output is shared within a frozen-source test invocation.
// Wrappers, staged bundles, execution paths and all actual runs stay case-local.
func buildRunTestExecutable(t testing.TB, command *exec.Cmd, destination string) ([]byte, error) {
	t.Helper()
	if command.Cancel != nil || command.WaitDelay != 0 || command.Stdin != nil || command.Stdout != nil || command.Stderr != nil || len(command.ExtraFiles) != 0 || command.SysProcAttr != nil || command.Process != nil {
		return command.CombinedOutput()
	}
	began := time.Now()
	if len(command.Args) < 4 || command.Args[1] != "build" {
		return nil, fmt.Errorf("test build assets require a Go executable build")
	}
	args := append([]string(nil), command.Args...)
	outputs := 0
	for i := 2; i+1 < len(args); i++ {
		if args[i] == "-o" && args[i+1] == destination {
			args[i+1] = "<case-local-executable>"
			outputs++
		}
	}
	if outputs != 1 {
		return nil, fmt.Errorf("test build assets require one exact output operand")
	}
	tool, err := filepath.EvalSymlinks(command.Path)
	if err != nil {
		return nil, err
	}
	dir, err := filepath.Abs(command.Dir)
	if err != nil {
		return nil, err
	}
	// Preserve the complete actual child environment. Only qualified runtime
	// path names may differ in its compiler key; all Go/race inputs remain.
	command.Env = command.Environ()
	keyEnvironment, qualified := runTestCompilerKeyEnvironment(command, args, command.Env)
	if qualified {
		// Cmd.Environ has already applied last-wins deduplication. Sort only
		// the private qualified key, never the actual child environment.
		slices.Sort(keyEnvironment)
	}
	identity, err := json.Marshal(struct {
		Tool, Path, Dir string
		Args, Env       []string
	}{tool, command.Path, dir, args, keyEnvironment})
	if err != nil {
		return nil, err
	}
	key := sha256.Sum256(identity)
	runTestBuildAssets.Lock()
	defer runTestBuildAssets.Unlock()
	if asset, ok := runTestBuildAssets.entries[key]; ok {
		info, err := os.Lstat(asset.path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("test build artifact is not a regular file")
		}
		body, err := os.ReadFile(asset.path)
		if err != nil {
			return nil, err
		}
		if sha256.Sum256(body) != asset.digest {
			return nil, fmt.Errorf("test build artifact changed")
		}
		file, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
		_, writeErr := file.Write(body)
		modeErr := file.Chmod(asset.mode)
		closeErr := file.Close()
		if writeErr != nil || modeErr != nil || closeErr != nil {
			_ = os.Remove(destination)
			return nil, fmt.Errorf("copy test executable: write=%v mode=%v close=%v", writeErr, modeErr, closeErr)
		}
		t.Logf("T005_BUILD_ASSET outcome=hit key=%x elapsed_seconds=%.9f bytes=%d start_unix_ns=%d end_unix_ns=%d", key, time.Since(began).Seconds(), len(body), began.UnixNano(), time.Now().UnixNano())
		return nil, nil
	}
	output, err := command.CombinedOutput()
	if err != nil {
		return output, err
	}
	info, err := os.Lstat(destination)
	if err != nil {
		return output, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return output, fmt.Errorf("fresh test build is not a regular executable")
	}
	body, err := os.ReadFile(destination)
	if err != nil {
		return output, err
	}
	if runTestBuildAssets.dir == "" {
		runTestBuildAssets.dir, err = os.MkdirTemp(runTestBuildAssets.root, "chorus-run-build-assets-")
		if err != nil {
			return output, err
		}
		runTestBuildAssets.entries = make(map[[32]byte]runTestBuildAsset)
	}
	artifact := filepath.Join(runTestBuildAssets.dir, fmt.Sprintf("%x", key))
	file, err := os.OpenFile(artifact, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0400)
	if err != nil {
		return output, err
	}
	_, writeErr := file.Write(body)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(artifact)
		return output, fmt.Errorf("record test build artifact: write=%v close=%v", writeErr, closeErr)
	}
	runTestBuildAssets.entries[key] = runTestBuildAsset{artifact, info.Mode().Perm(), sha256.Sum256(body)}
	t.Logf("T005_BUILD_ASSET outcome=miss key=%x elapsed_seconds=%.9f bytes=%d start_unix_ns=%d end_unix_ns=%d", key, time.Since(began).Seconds(), len(body), began.UnixNano(), time.Now().UnixNano())
	return output, nil
}

// These exact runtime/test inputs are not compiler inputs in the frozen
// qualified closure. Unknown names/tools/config retain the full key.
func runTestCompilerKeyEnvironment(command *exec.Cmd, args, environment []string) ([]string, bool) {
	value := func(name string) string {
		for i := len(environment) - 1; i >= 0; i-- {
			if v, ok := strings.CutPrefix(environment[i], name+"="); ok {
				return v
			}
		}
		return ""
	}
	if command.Path != runTestBuildAssets.goTool || value("PATH") != runTestBuildAssets.compilerPATH || value("GOENV") != "off" || value("GOWORK") != "off" || value("GOTOOLCHAIN") != "local" || value("GOROOT") != runTestBuildAssets.compilerGOROOT {
		return environment, false
	}
	if flags := value("GOFLAGS"); flags != "" && flags != "-race" {
		return environment, false
	}
	for _, name := range []string{"CC", "CXX", "FC", "PKG_CONFIG", "GCCGO", "GOCACHEPROG", "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_FFLAGS", "CGO_LDFLAGS", "CGO_CFLAGS_ALLOW", "CGO_CPPFLAGS_ALLOW", "CGO_LDFLAGS_ALLOW", "GO_EXTLINK_ENABLED", "LD_PRELOAD", "LD_LIBRARY_PATH", "GCC_EXEC_PREFIX", "COMPILER_PATH", "LIBRARY_PATH", "C_INCLUDE_PATH", "CPLUS_INCLUDE_PATH", "CPATH", "AR", "AS", "LD"} {
		if value(name) != "" {
			return environment, false
		}
	}
	client := len(args) == 5 && args[1] == "build" && args[2] == "-o" && args[4] == "../inference/testdata/fakeclient"
	cli := len(args) == 10 && args[1] == "build" && args[2] == "-p=1" && args[3] == "-buildvcs=false" && args[4] == "-trimpath" && args[5] == "-ldflags" && args[7] == "-o" && args[9] == "./cmd/chorus-review"
	if cli {
		fields := strings.Fields(args[6])
		cli = len(fields) == 4 && fields[0] == "-X" && fields[2] == "-X"
		if cli {
			switch fields[1] {
			case "github.com/wikey/chorus-review/internal/buildinfo.version=v0.0.0-spec047-ballots",
				"github.com/wikey/chorus-review/internal/buildinfo.version=v0.0.0-spec047-review-process",
				"github.com/wikey/chorus-review/internal/buildinfo.version=v0.0.0-spec047-adjust-resume",
				"github.com/wikey/chorus-review/internal/buildinfo.version=v0.0.0-spec047-review-resume",
				"github.com/wikey/chorus-review/internal/buildinfo.version=v0.0.0-spec047-adjust-recovery",
				"github.com/wikey/chorus-review/internal/buildinfo.version=v0.0.0-spec047-cumulative-omit",
				"github.com/wikey/chorus-review/internal/buildinfo.version=v0.0.0-spec047-framing-input",
				"github.com/wikey/chorus-review/internal/buildinfo.version=v0.0.0-spec051-report-completion",
				"github.com/wikey/chorus-review/internal/buildinfo.version=v0.0.0-managed-dependency-test":
			default:
				cli = false
			}
		}
		if cli {
			commit, ok := strings.CutPrefix(fields[3], "github.com/wikey/chorus-review/internal/buildinfo.commit=")
			_, err := hex.DecodeString(commit)
			cli = ok && len(commit) == 40 && err == nil
		}
	}
	if !client && !cli {
		return environment, false
	}
	key := make([]string, 0, len(environment))
	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, "=")
		if !slices.Contains(runTestRuntimeEnvironmentNames, name) && !slices.Contains(runTestParentInputEnvironmentNames, name) {
			key = append(key, entry)
		}
	}
	return key, true
}

func removeRunTestBuildAssets() error {
	runTestBuildAssets.Lock()
	defer runTestBuildAssets.Unlock()
	if runTestBuildAssets.dir == "" {
		return nil
	}
	return os.RemoveAll(runTestBuildAssets.dir)
}

func TestRunTestRuntimeEnvironmentInventory(t *testing.T) {
	body, err := os.ReadFile(productTestPath(t, "internal/inference/testdata/fakeclient/main.go"))
	if err != nil {
		t.Fatal(err)
	}
	readers := regexp.MustCompile(`os.Getenv\("(CHORUS_FIXTURE_[A-Z0-9_]+)"\)`).FindAllSubmatch(body, -1)
	seen := map[string]bool{}
	for _, reader := range readers {
		seen[string(reader[1])] = true
	}
	got := make([]string, 0, len(seen))
	for name := range seen {
		got = append(got, name)
	}
	slices.Sort(got)
	// Main added these runtime readers after the compiler closure was qualified.
	// They remain keyed in full; observing a reader does not qualify exclusion.
	keyed := []string{"CHORUS_FIXTURE_DIRTY_TASK_PREFIX", "CHORUS_FIXTURE_EMPTY_REVIEW_ROLE", "CHORUS_FIXTURE_EMPTY_REVIEW_WHEN_FILE"}
	want := append(slices.Clone(runTestRuntimeEnvironmentNames), keyed...)
	slices.Sort(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatal("runtime reader inventory changed; classify the new inputs", got)
	}
	var parentReaders []byte
	for _, file := range []string{"log_composition_legacy_cutover_test.go", "log_options_input_test.go", "log_framing_input_test.go", "generated_options_controls_051_test.go"} {
		data, err := os.ReadFile(productTestPath(t, "internal/run/"+file))
		if err != nil {
			t.Fatal(err)
		}
		parentReaders = append(parentReaders, data...)
	}
	for _, name := range runTestParentInputEnvironmentNames {
		if !bytes.Contains(parentReaders, []byte(`os.Getenv("`+name+`")`)) {
			t.Fatal("parent test reader lacks its source binding", name)
		}
	}
}

func TestRunTestCompilerKeyGuard(t *testing.T) {
	command := exec.Command(runTestBuildAssets.goTool, "build", "-o", "/private/program", "../inference/testdata/fakeclient")
	base := []string{"PATH=" + runTestBuildAssets.compilerPATH, "GOROOT=" + runTestBuildAssets.compilerGOROOT, "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "CHORUS_FIXTURE_COUNT_FILE=A", "CHORUS_FIXTURE_PARALLEL_DIR=A", "CHORUS_FIXTURE_CONCURRENCY_DIR=A"}
	inheritedCuts := []string{
		"CHORUS_TEST_REVIEW_APPROVAL_CUT=retained",
		"CHORUS_TEST_OPTIONS_CHOICE_CUT=retained",
		"CHORUS_TEST_IMPLEMENTATION_REPORT_CUT=retained",
		"CHORUS_TEST_OPTIONS_INPUT_CUT=retained",
		"CHORUS_TEST_OPTIONS_RECOVERY_CUT=retained",
		"CHORUS_TEST_OPTIONS_RETRY_SETTLEMENT_CUT=retained",
		"CHORUS_TEST_OPTIONS_SEMANTIC_FAILURE_CUT=retained",
		"CHORUS_TEST_OPTIONS_FAILED_CUT=retained",
		"CHORUS_TEST_OPTIONS_ANSWER_CUT=retained",
		"CHORUS_TEST_OPTIONS_ARTIFACT_CUT=retained",
		"CHORUS_TEST_OPTIONS_PRESTART_CUT=retained",
		"CHORUS_TEST_OPTIONS_GENERATION_SETTLEMENT_CUT=retained",
		"CHORUS_TEST_OPTIONS_GENERATION_PLAN_CUT=retained",
		"CHORUS_TEST_OPTIONS_EVAL_RECOVERY_CUT=retained",
		"CHORUS_TEST_OPTIONS_EVAL_RECOVERY_STARTED_CUT=retained",
		"CHORUS_TEST_OPTIONS_EVAL_RETRY_SETTLEMENT_CUT=retained",
		"CHORUS_TEST_OPTIONS_EVAL_FAILED_CUT=retained",
		"CHORUS_TEST_OPTIONS_EVAL_SETTLEMENT_CUT=retained",
		"CHORUS_TEST_OPTIONS_EVAL_ARTIFACT_CUT=retained",
		"CHORUS_TEST_OPTIONS_EVAL_PRESTART_CUT=retained",
		"CHORUS_TEST_OPTIONS_EVAL_PLAN_CUT=retained",
	}
	base = append(base, inheritedCuts...)
	keyedRuntime := []string{"CHORUS_FIXTURE_EMPTY_REVIEW_ROLE=retained", "CHORUS_FIXTURE_EMPTY_REVIEW_WHEN_FILE=retained"}
	base = append(base, keyedRuntime...)
	base = append(base, "CHORUS_FIXTURE_KEY_PROBE=retained")
	key, qualified := runTestCompilerKeyEnvironment(command, command.Args, base)
	if !qualified || len(key) != len(base)-3 || key[len(key)-1] != "CHORUS_FIXTURE_KEY_PROBE=retained" {
		t.Fatal("closed compiler key did not retain its exact scope", key, qualified)
	}
	for _, input := range append(slices.Clone(inheritedCuts), keyedRuntime...) {
		if !slices.Contains(key, input) {
			t.Fatal("closed compiler key lost an inherited cut input", input, key)
		}
	}
	for _, override := range []string{"PATH=other", "GOROOT=other", "GOENV=other", "GOWORK=other", "GOTOOLCHAIN=auto", "GOFLAGS=-toolexec=other", "CC=other", "CGO_CFLAGS=-fplugin=other", "GOCACHEPROG=other", "LD_PRELOAD=other"} {
		environment := append(append([]string(nil), base...), override)
		got, qualified := runTestCompilerKeyEnvironment(command, command.Args, environment)
		if qualified || !reflect.DeepEqual(got, environment) {
			t.Fatal("unqualified closure lost full environment", override)
		}
	}
	otherTool := *command
	otherTool.Path += "-other"
	if got, qualified := runTestCompilerKeyEnvironment(&otherTool, command.Args, base); qualified || !reflect.DeepEqual(got, base) {
		t.Fatal("different compiler lost full environment")
	}
	otherArgs := append(append([]string(nil), command.Args...), "-toolexec=other")
	if got, qualified := runTestCompilerKeyEnvironment(command, otherArgs, base); qualified || !reflect.DeepEqual(got, base) {
		t.Fatal("different build shape lost full environment")
	}
	cli := []string{"go", "build", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", "-X github.com/wikey/chorus-review/internal/buildinfo.version=v0.0.0-spec047-ballots -X github.com/wikey/chorus-review/internal/buildinfo.commit=" + strings.Repeat("a", 40), "-o", "/private/cli", "./cmd/chorus-review"}
	for _, version := range []string{"v0.0.0-spec047-ballots", "v0.0.0-spec047-framing-input", "v0.0.0-spec051-report-completion", "v0.0.0-managed-dependency-test"} {
		adopted := append([]string(nil), cli...)
		adopted[6] = strings.Replace(adopted[6], "v0.0.0-spec047-ballots", version, 1)
		if _, qualified := runTestCompilerKeyEnvironment(command, adopted, base); !qualified {
			t.Fatal("exact adopted CLI was not recognized", version)
		}
	}
	unadopted := append([]string(nil), cli...)
	unadopted[6] = strings.Replace(unadopted[6], "v0.0.0-spec047-ballots", "v0.0.0-unadopted", 1)
	if _, qualified := runTestCompilerKeyEnvironment(command, unadopted, base); qualified {
		t.Fatal("unadopted CLI lost its complete environment")
	}
	cli[6] += " -extld=other"
	if got, qualified := runTestCompilerKeyEnvironment(command, cli, base); qualified || !reflect.DeepEqual(got, base) {
		t.Fatal("changed linker flags lost full environment")
	}
}

func TestRunTestBuildVariantEquivalence(t *testing.T) {
	source := productTestPath(t, ".")
	head := exec.Command("git", "rev-parse", "HEAD")
	head.Dir = source
	commit, err := head.Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, flags := range []string{"", "-race"} {
		name := "ordinary"
		if flags != "" {
			name = "race"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("GOFLAGS", flags)
			for _, kind := range []string{"client", "spec047-ballots", "spec047-review-process", "spec047-adjust-resume", "spec047-review-resume", "spec047-adjust-recovery", "spec047-cumulative-omit", "spec047-framing-input", "spec051-report-completion", "managed-dependency-test"} {
				t.Run(kind, func(t *testing.T) {
					command := func(destination string) *exec.Cmd {
						if kind == "client" {
							c := exec.Command("go", "build", "-o", destination, "../inference/testdata/fakeclient")
							c.Dir = "."
							return c
						}
						buildCommit := strings.TrimSpace(string(commit))
						if kind == "managed-dependency-test" {
							buildCommit = strings.Repeat("c", 40)
						}
						ldflags := fmt.Sprintf("-X github.com/wikey/chorus-review/internal/buildinfo.version=v0.0.0-%s -X github.com/wikey/chorus-review/internal/buildinfo.commit=%s", kind, buildCommit)
						c := exec.Command("go", "build", "-p=1", "-buildvcs=false", "-trimpath", "-ldflags", ldflags, "-o", destination, "./cmd/chorus-review")
						c.Dir = source
						return c
					}
					root := t.TempDir()
					pathVariables := append(slices.Clone(runTestRuntimeEnvironmentNames), runTestParentInputEnvironmentNames...)
					for _, name := range pathVariables {
						t.Setenv(name, filepath.Join(root, "runtime-A-"+name))
					}
					first, second, fresh := filepath.Join(root, "first"), filepath.Join(root, "second"), filepath.Join(root, "uncached")
					for _, path := range []string{first, second} {
						if output, err := buildRunTestExecutable(t, command(path), path); err != nil {
							t.Fatalf("build/copy variant: %s %v", output, err)
						}
					}
					keyCommand := command(first)
					_, pathKeyQualified := runTestCompilerKeyEnvironment(keyCommand, keyCommand.Args, keyCommand.Environ())
					runTestBuildAssets.Lock()
					entriesBeforePathChange := len(runTestBuildAssets.entries)
					runTestBuildAssets.Unlock()
					for _, name := range pathVariables {
						t.Setenv(name, filepath.Join(root, "runtime-B-"+name))
					}
					freshCommand := command(fresh)
					freshCommand.Env = freshCommand.Environ()
					slices.Reverse(freshCommand.Env)
					if output, err := freshCommand.CombinedOutput(); err != nil {
						t.Fatalf("uncached exact variant: %s %v", output, err)
					}
					want, err := os.ReadFile(fresh)
					if err != nil {
						t.Fatal(err)
					}
					metadata := func(path string) map[string]any {
						body, err := exec.Command("go", "version", "-m", "-json", path).Output()
						if err != nil {
							t.Fatal(err)
						}
						var result map[string]any
						if err := json.Unmarshal(body, &result); err != nil {
							t.Fatal(err)
						}
						return result
					}
					wantMetadata := metadata(fresh)
					race := false
					for _, value := range wantMetadata["Settings"].([]any) {
						setting := value.(map[string]any)
						if setting["Key"] == "-race" && setting["Value"] == "true" {
							race = true
						}
					}
					if race != (flags == "-race") {
						t.Fatal("actual native variant has wrong race instrumentation", wantMetadata)
					}
					wantInfo, err := os.Stat(fresh)
					if err != nil {
						t.Fatal(err)
					}
					var prior os.FileInfo
					for _, path := range []string{first, second} {
						body, err := os.ReadFile(path)
						info, statErr := os.Lstat(path)
						if err != nil || statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm() != wantInfo.Mode().Perm() || !bytes.Equal(body, want) || !reflect.DeepEqual(metadata(path), wantMetadata) || os.SameFile(info, wantInfo) || prior != nil && os.SameFile(prior, info) {
							t.Fatal("cached variant differs from independent fresh executable", err, statErr)
						}
						prior = info
					}
					if err := os.Chmod(first, 0600); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(first, []byte("one private copy only"), 0600); err != nil {
						t.Fatal(err)
					}
					if err := os.Remove(first); err != nil {
						t.Fatal(err)
					}
					third := filepath.Join(root, "third")
					thirdCommand := command(third)
					thirdCommand.Env = thirdCommand.Environ()
					slices.Reverse(thirdCommand.Env)
					if output, err := buildRunTestExecutable(t, thirdCommand, third); err != nil {
						t.Fatalf("copy after private mutation: %s %v", output, err)
					}
					for _, path := range []string{second, third} {
						body, err := os.ReadFile(path)
						info, statErr := os.Stat(path)
						if err != nil || statErr != nil || info.Mode().Perm() != wantInfo.Mode().Perm() || !bytes.Equal(body, want) {
							t.Fatal("native variant mutation escaped its private copy", err, statErr)
						}
					}
					runTestBuildAssets.Lock()
					entriesAfterPathChange := len(runTestBuildAssets.entries)
					runTestBuildAssets.Unlock()
					wantEntries := entriesBeforePathChange
					if !pathKeyQualified {
						wantEntries++
					}
					if entriesAfterPathChange != wantEntries {
						t.Fatal("runtime-path reuse escaped its qualified compiler scope", pathKeyQualified, entriesBeforePathChange, entriesAfterPathChange)
					}
					if kind == "client" {
						beforeConfig := command(filepath.Join(root, "before-config-key"))
						beforeKey, _ := runTestCompilerKeyEnvironment(beforeConfig, beforeConfig.Args, beforeConfig.Environ())
						configHome := filepath.Join(root, "private-config-home")
						configRoot := filepath.Join(configHome, "chorus-review")
						if err := os.MkdirAll(configRoot, 0700); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(filepath.Join(configRoot, "config.yaml"), []byte("configuration_version: 1\n"), 0600); err != nil {
							t.Fatal(err)
						}
						t.Setenv("XDG_CONFIG_HOME", configHome)
						afterConfig := command(filepath.Join(root, "uncached-after-config"))
						afterKey, _ := runTestCompilerKeyEnvironment(afterConfig, afterConfig.Args, afterConfig.Environ())
						if reflect.DeepEqual(beforeKey, afterKey) || !slices.Contains(afterKey, "XDG_CONFIG_HOME="+configHome) {
							t.Fatal("private configuration was excluded from the full compiler key")
						}
						if output, err := afterConfig.CombinedOutput(); err != nil {
							t.Fatalf("uncached client after private configuration: %s %v", output, err)
						}
						body, err := os.ReadFile(afterConfig.Args[3])
						info, statErr := os.Lstat(afterConfig.Args[3])
						if err != nil || statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm() != wantInfo.Mode().Perm() || !bytes.Equal(body, want) || !reflect.DeepEqual(metadata(afterConfig.Args[3]), wantMetadata) {
							t.Fatal("client compilation moved across private configuration changed executable", err, statErr)
						}
						t.Log("T015_COMPILER_CONFIGURATION_ORDER fresh_before_vs_after_private_XDG_equal=true XDG_retained_in_full_key=true")
					}
					t.Logf("T005_BUILD_EQUIVALENCE runtime_path_values_A_vs_B_equal=true unique_env_order_A_vs_reversed_B_equal=true qualified_fixture_runtime_key=%t kind=%s goflags=%q bytes=%d sha256=%x actual_race=%t metadata=%s", pathKeyQualified, kind, flags, len(want), sha256.Sum256(want), race, mustBuildMetadataJSON(t, wantMetadata))
				})
			}
		})
	}
}

func mustBuildMetadataJSON(t *testing.T, value any) []byte {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestRunTestBuildKeyAndFailures(t *testing.T) {
	realGo, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	counter := filepath.Join(root, "builds")
	wrapper := filepath.Join(root, "go-one")
	alternate := filepath.Join(root, "go-two")
	body := fmt.Sprintf("#!/bin/sh\nprintf 'build\\n' >> %q\nif [ \"${T005_TEST_BUILD_FAIL:-}\" = 1 ]; then\n prior=\n for arg do\n  if [ \"$prior\" = -o ]; then printf partial > \"$arg\"; fi\n  prior=$arg\n done\n exit 23\nfi\nexec %q \"$@\"\n", counter, realGo)
	for _, path := range []string{wrapper, alternate} {
		if err := os.WriteFile(path, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	base := os.Environ()
	target := productTestPath(t, "internal/inference/testdata/fakeclient")
	command := func(tool, dir, destination string, extraArgs, extraEnv []string) *exec.Cmd {
		args := append([]string{"build"}, extraArgs...)
		args = append(args, "-o", destination, target)
		c := exec.Command(tool, args...)
		c.Dir, c.Env = dir, append(append([]string(nil), base...), extraEnv...)
		return c
	}
	count := func(want int) {
		data, err := os.ReadFile(counter)
		if err != nil || strings.Count(string(data), "build\n") != want {
			t.Fatalf("build count=%q want=%d: %v", data, want, err)
		}
	}
	run := func(tool, dir string, extraArgs, extraEnv []string) {
		path := filepath.Join(t.TempDir(), "program")
		if output, err := buildRunTestExecutable(t, command(tool, dir, path, extraArgs, extraEnv), path); err != nil {
			t.Fatalf("build variant: %s %v", output, err)
		}
	}
	run(wrapper, ".", nil, nil)
	run(wrapper, ".", nil, nil)
	count(1)
	run(wrapper, ".", []string{"-ldflags=-buildid=t005-distinct"}, nil)
	count(2)
	run(wrapper, productTestPath(t, "."), nil, nil)
	count(3)
	run(alternate, ".", nil, nil)
	count(4)
	run(wrapper, ".", nil, []string{"CHORUS_FIXTURE_KEY_PROBE=distinct"})
	run(wrapper, ".", nil, []string{"CHORUS_FIXTURE_KEY_PROBE=distinct"})
	count(5)
	probeFlags := "-race"
	if os.Getenv("GOFLAGS") == probeFlags {
		probeFlags = ""
	}
	run(wrapper, ".", nil, []string{"GOFLAGS=" + probeFlags})
	count(6)
	failed := filepath.Join(t.TempDir(), "partial")
	for range 2 {
		c := command(wrapper, ".", failed, nil, []string{"T005_TEST_BUILD_FAIL=1"})
		if _, err := buildRunTestExecutable(t, c, failed); err == nil {
			t.Fatal("failing compiler was accepted")
		}
		data, err := os.ReadFile(failed)
		if err != nil || string(data) != "partial" {
			t.Fatal("controlled failure did not leave its actual partial output", err)
		}
	}
	count(8)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	path := filepath.Join(t.TempDir(), "cancelled")
	c := exec.CommandContext(ctx, wrapper, "build", "-o", path, target)
	c.Dir, c.Env = ".", append([]string(nil), base...)
	if _, err := buildRunTestExecutable(t, c, path); !errors.Is(err, context.Canceled) {
		t.Fatal("build reuse bypassed an existing command context", err)
	}
	count(8)
}

func TestBuildFixtureArtifactReuse(t *testing.T) {
	realGo, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	counter := filepath.Join(root, "builds")
	wrapper := filepath.Join(root, "go")
	body := fmt.Sprintf("#!/bin/sh\nprintf 'build\\n' >> %q\nexec %q \"$@\"\n", counter, realGo)
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	first, second := buildFixture(t), buildFixture(t)
	count, err := os.ReadFile(counter)
	if err != nil || strings.Count(string(count), "build\n") != 1 {
		t.Fatalf("identical fixture setup rebuilt instead of copying a fresh artifact: builds=%q err=%v", count, err)
	}
	fresh := filepath.Join(t.TempDir(), "fresh")
	command := exec.Command(realGo, "build", "-o", fresh, "../inference/testdata/fakeclient")
	command.Dir = "."
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("independent fresh build: %s %v", output, err)
	}
	want, err := os.ReadFile(fresh)
	if err != nil {
		t.Fatal(err)
	}
	wantInfo, err := os.Stat(fresh)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{first, second} {
		got, err := os.ReadFile(path)
		info, statErr := os.Lstat(path)
		if err != nil || statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm() != wantInfo.Mode().Perm() || !bytes.Equal(got, want) || os.SameFile(info, wantInfo) {
			t.Fatalf("private fixture differs from fresh output: %s %v %v", path, err, statErr)
		}
	}
	firstInfo, _ := os.Stat(first)
	secondInfo, _ := os.Stat(second)
	if first == second || os.SameFile(firstInfo, secondInfo) {
		t.Fatal("fixtures share an execution path or writable inode")
	}
	if err := os.Chmod(first, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(first, []byte("private mutation"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	third := buildFixture(t)
	for _, path := range []string{second, third} {
		got, err := os.ReadFile(path)
		info, statErr := os.Stat(path)
		if err != nil || statErr != nil || info.Mode().Perm() != wantInfo.Mode().Perm() || !bytes.Equal(got, want) {
			t.Fatal("one fixture mutation escaped its own copy", err, statErr)
		}
	}
}
