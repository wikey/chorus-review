//go:build linux

package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const intakeChildMode = "CHORUS_SOURCE_INTAKE_EFFECT_CHILD"
const intakeChildRoot = "CHORUS_SOURCE_INTAKE_EFFECT_ROOT"

func TestSourcePolicyRefusalBeforeEffects(t *testing.T) {
	if mode := os.Getenv(intakeChildMode); mode != "" {
		runIntakeEffectChild(t, os.Getenv(intakeChildRoot), mode)
		return
	}
	if os.Getenv("CHORUS_SC006_OUTER_TRACE") == "1" && os.Getenv("CHORUS_REQUIRE_SOURCE_INTAKE_EFFECT_TRACE") != "1" {
		t.Skip("run the intake witness outside the suite-wide trace")
	}
	tracer, err := exec.LookPath("strace")
	if err != nil {
		if os.Getenv("CHORUS_REQUIRE_SOURCE_INTAKE_EFFECT_TRACE") == "1" {
			t.Fatal("strace is required for source-policy effect evidence")
		}
		t.Skip("strace unavailable")
	}
	for _, mode := range []string{"valid", "count-absent", "count-existing", "file-absent", "file-existing", "blob-absent", "blob-existing", "aggregate-absent", "aggregate-existing"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			tracePath := filepath.Join(t.TempDir(), "effects.trace")
			// -y annotates directory and file descriptors, including fd writes
			// and syncs. Trace attempts regardless of their return value.
			calls := "%file,write,writev,pwrite64,pwritev,pwritev2,ftruncate,fsync,fdatasync,syncfs,sync_file_range,sendfile,copy_file_range,fallocate,splice,fchmod,fchown,fsetxattr,fremovexattr"
			cmd := exec.Command(tracer, "-f", "-qq", "-y", "-s", "4096", "-e", "trace="+calls, "-o", tracePath, os.Args[0], "-test.run=^TestSourcePolicyRefusalBeforeEffects$", "-test.count=1")
			cmd.Env = append(os.Environ(), intakeChildMode+"="+mode, intakeChildRoot+"="+root)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("traced child: %v\n%s", err, output)
			}
			trace, err := os.ReadFile(tracePath)
			if err != nil {
				t.Fatal(err)
			}
			client, err := os.ReadFile(filepath.Join(root, "trace-client"))
			if err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(root, "invocation-marker")
			lines := strings.Split(string(trace), "\n")
			started, parentSynced := false, false
			var launches, mutations []string
			control := map[string]bool{}
			for _, line := range lines {
				call := intakeTraceCall(line)
				if !started {
					if intakeOpenCall(call) && strings.Contains(line, `"`+marker+`"`) && strings.Contains(line, "O_CREAT") {
						started = true
					}
					continue
				}
				if call == "execve" || call == "execveat" {
					launches = append(launches, line)
				}
				if intakeRootMutation(root, line, call) {
					mutations = append(mutations, line)
					parentSynced = parentSynced || call == "fsync" && strings.Contains(line, "<"+root+">")
				}
				if strings.HasPrefix(mode, "count-") && intakeOpenCall(call) && intakePathSeen(filepath.Join(root, "input"), line) {
					t.Fatalf("count refusal opened selected input: %s", line)
				}
				if strings.HasPrefix(mode, "aggregate-") && intakeOpenCall(call) && strings.Contains(line, "later-missing-path") {
					t.Fatalf("aggregate refusal read ahead: %s", line)
				}
				if intakeRootMutation(root, line, call) && strings.Contains(line, "transient-effect-control") {
					control[call] = true
				}
			}
			if !started {
				t.Fatal("missing invocation marker")
			}
			if mode == "valid" {
				// The provider-free client uses the normal local owner and MCP
				// submission helpers. Count only actual fixture exec, not access probes.
				fixtureExecs := 0
				for _, line := range launches {
					switch {
					case strings.Contains(line, `execve("`+string(client)+`"`):
						fixtureExecs++
					case strings.Contains(line, `execve("`+os.Args[0]+`"`) && (strings.Contains(line, `"--chorus-private-attempt-owner-probe"`) || strings.Contains(line, `"mcp-submit"`)):
					default:
						t.Fatalf("unexpected launch in fixture control: %s", line)
					}
				}
				if fixtureExecs != 1 {
					t.Fatalf("fixture execs=%d, want one: %v", fixtureExecs, launches)
				}
				for _, call := range []string{"openat", "write", "fsync", "unlinkat"} {
					if !control[call] {
						t.Fatalf("detector missed descriptor-relative transient %s", call)
					}
				}
				if !control["renameat"] && !control["renameat2"] {
					t.Fatal("detector missed descriptor-relative transient rename")
				}
				if !parentSynced {
					t.Fatal("detector missed managed root's parent directory sync")
				}
			} else if len(launches) != 0 || len(mutations) != 0 {
				t.Fatalf("refusal attempted effects: exec=%v mutations=%v", launches, mutations)
			}
		})
	}
}

var intakeCallPattern = regexp.MustCompile(`^(?:[0-9]+\s+)?([a-zA-Z0-9_]+)\(`)

func intakeTraceCall(line string) string {
	if match := intakeCallPattern.FindStringSubmatch(line); match != nil {
		return match[1]
	}
	return ""
}

func intakeOpenCall(call string) bool { return call == "open" || call == "openat" || call == "openat2" }

func intakePathSeen(root, line string) bool {
	return strings.Contains(line, `"`+root+`"`) || strings.Contains(line, `"`+root+`/`) || strings.Contains(line, "<"+root+">") || strings.Contains(line, "<"+root+"/")
}

func intakeRootMutation(root, line, call string) bool {
	if !intakePathSeen(root, line) {
		return false
	}
	if intakeOpenCall(call) {
		for _, flag := range []string{"O_WRONLY", "O_RDWR", "O_CREAT", "O_TRUNC", "O_TMPFILE", "O_APPEND"} {
			if strings.Contains(line, flag) {
				return true
			}
		}
		return false
	}
	switch call {
	case "creat", "mkdir", "mkdirat", "rename", "renameat", "renameat2", "unlink", "unlinkat", "rmdir", "link", "linkat", "symlink", "symlinkat", "truncate", "ftruncate", "mknod", "mknodat", "chmod", "fchmodat", "fchmodat2", "fchmod", "chown", "lchown", "fchownat", "fchown", "utime", "utimes", "utimensat", "setxattr", "lsetxattr", "fsetxattr", "removexattr", "lremovexattr", "fremovexattr", "write", "writev", "pwrite64", "pwritev", "pwritev2", "fsync", "fdatasync", "syncfs", "sync_file_range", "sendfile", "copy_file_range", "fallocate", "splice":
		return true
	default:
		return false
	}
}

func runIntakeEffectChild(t *testing.T, root, mode string) {
	t.Helper()
	fixture, existing, _ := strings.Cut(mode, "-")
	args := stageIntakeCLI(t, root, fixture)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	storage := filepath.Join(root, "storage")
	if existing == "absent" && (fixture == "aggregate" || fixture == "blob") {
		check(os.Remove(storage))
	}
	sentinel := filepath.Join(storage, "sentinel")
	if existing == "existing" {
		check(os.MkdirAll(storage, 0700))
		check(os.WriteFile(sentinel, []byte("untouched"), 0600))
	}
	if fixture == "aggregate" {
		check(os.WriteFile(filepath.Join(root, "input", "extra.md"), []byte("x"), 0600))
	}
	config, err := os.ReadFile(filepath.Join(cliFixtureConfigRoot(root), "target-catalog.yaml"))
	check(err)
	var client string
	for _, line := range strings.Split(string(config), "\n") {
		if tail, ok := strings.CutPrefix(strings.TrimSpace(line), "client_executable_path:"); ok {
			client = strings.TrimSpace(tail)
			break
		}
	}
	if !filepath.IsAbs(client) {
		t.Fatal("staged fixture client is not absolute")
	}
	check(os.WriteFile(filepath.Join(root, "trace-client"), []byte(client), 0600))
	marker, err := os.OpenFile(filepath.Join(root, "invocation-marker"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	check(err)
	check(marker.Close())
	if fixture == "valid" {
		parent, err := os.OpenRoot(root)
		check(err)
		const name = "transient-effect-control"
		f, err := parent.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		check(err)
		_, err = f.WriteString("temporary")
		check(err)
		check(f.Sync())
		check(f.Close())
		check(parent.Rename(name, name+"-renamed"))
		check(parent.Remove(name + "-renamed"))
		dir, err := parent.Open(".")
		check(err)
		check(dir.Sync())
		check(dir.Close())
		check(parent.Close())
	}
	var out, diagnostic bytes.Buffer
	code := Run(context.Background(), args, &out, &diagnostic)
	result := decodeResult(t, out.Bytes())
	if fixture == "valid" {
		if code != 0 || result["run"] == nil || result["status"] != "terminal" {
			t.Fatalf("valid control: code=%d result=%v diagnostic=%q", code, result, diagnostic.String())
		}
		return
	}
	want := map[string]string{"count": "configuration_decode_failed", "file": "per_source_file", "blob": "per_source_blob", "aggregate": "presented source aggregate exceeds"}[fixture]
	if code != 1 || result["run"] != nil || result["failure_code"] != "sing_failed" || !strings.Contains(diagnostic.String(), want) {
		t.Fatalf("wrong refusal: code=%d result=%v diagnostic=%q", code, result, diagnostic.String())
	}
	entries, err := os.ReadDir(storage)
	if existing == "absent" {
		if !os.IsNotExist(err) {
			t.Fatalf("absent root changed: %v %v", entries, err)
		}
	} else {
		check(err)
		data, err := os.ReadFile(sentinel)
		check(err)
		if len(entries) != 1 || entries[0].Name() != "sentinel" || string(data) != "untouched" {
			t.Fatalf("existing root changed: %v", entries)
		}
	}
}
