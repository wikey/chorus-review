//go:build darwin && arm64 && cgo

package inference

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func darwinOwnerCLI(t *testing.T) string {
	t.Helper()
	path := os.Getenv("CHORUS_DARWIN_T007_CLI")
	if !filepath.IsAbs(path) {
		t.Skip("requires the exact native CLI artifact")
	}
	return path
}

func darwinOwnerCase(t *testing.T, argv ...string) darwinOwnerInvocation {
	t.Helper()
	return darwinOwnerCaseAt(t, t.TempDir(), argv...)
}

func darwinOwnerCaseAt(t *testing.T, root string, argv ...string) darwinOwnerInvocation {
	t.Helper()
	r := darwinOwnerInvocation{AttemptID: "controlled-057", ClientRef: "fixture", Argv: argv, WorkDir: filepath.Join(root, "client-work"), EvidenceDir: filepath.Join(root, "evidence")}
	for _, dir := range []string{r.WorkDir, r.EvidenceDir} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func assertDarwinObservation(t *testing.T, r darwinOwnerInvocation, trigger string) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(r.EvidenceDir, darwinObservationName))
	if err != nil {
		t.Fatal(err)
	}
	var observation darwinGroupObservation
	if err = json.Unmarshal(content, &observation); err != nil {
		t.Fatal(err)
	}
	if observation.Kind != "darwin_owned_group_point_in_time_v1" || observation.AttemptID != r.AttemptID || observation.ClientRef != r.ClientRef || observation.LiveMembers != 0 || observation.NonGroup != "unknown" || observation.Trigger != trigger || observation.SampleNS <= 0 {
		t.Fatalf("wrong scoped observation: %+v", observation)
	}
}

func TestDarwinNativeCredentialHandoff057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	for _, tc := range []struct {
		channel NativeCredentialChannel
		wiring  string
		name    string
	}{
		{NativeCredentialPiOpenAIKey, WiringPiExtension, "OPENAI_API_KEY"},
		{NativeCredentialClaudeAnthropicKey, WiringMCPStdio, "ANTHROPIC_API_KEY"},
		{NativeCredentialClaudeSubscription, WiringMCPStdio, "CLAUDE_CODE_OAUTH_TOKEN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const synthetic = "fixture-opaque-credential-057"
			environment, ok := prepareNativeCredential([]string{"LC_ALL=C"}, tc.channel, tc.wiring, func(name string) (string, bool) { return synthetic, name == tc.name })
			if !ok {
				t.Fatal("named synthetic input refused")
			}
			script := `test -n "${` + tc.name + `:-}" || exit 78; printf 'out:%s\n' "${` + tc.name + `}"; printf 'err:%s\n' "${` + tc.name + `}" >&2`
			req := darwinOwnerCase(t, "/bin/sh", "-c", script)
			req.Environment = &environment.entries
			limits := Limits{TimeoutMS: 3000, TermGraceMS: 300, MaxStdoutBytes: 2048, MaxStderrBytes: 2048}
			got, err := runDarwinOwnedControlledWithCredential(t.Context(), cli, req, limits, nil, environment.opaque)
			if err != nil || got.start != ownerKnownStarted || !got.ownerJoined || !got.streamsJoined || got.process.ExitCode == nil || *got.process.ExitCode != 0 {
				t.Fatalf("synthetic credential handoff did not complete: %v", err)
			}
			if string(got.process.Stdout) != "out:<redacted:credential-v1>\n" || string(got.process.Stderr) != "err:<redacted:credential-v1>\n" || got.process.StdoutRedactions != 1 || got.process.StderrRedactions != 1 {
				t.Fatal("captured literal echoes were not masked before returning evidence")
			}
		})
	}
}

func TestCatalogNativeOwnerLaunch057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	for _, allow := range []bool{true, false} {
		t.Run(strconv.FormatBool(allow), func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			client, marker := filepath.Join(root, "catalog-client"), filepath.Join(root, "client-started")
			if err := os.WriteFile(client, []byte("#!/bin/sh\nprintf '%s' \"$CHORUS_CATALOG_TEST\" > \"$1\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CHORUS_CATALOG_TEST", "selected-client-environment")
			spec := AttemptSpec{Profile: LaunchProfile{
				ClientRef: "ordinary-catalog-client", ClientExecutablePath: client, WiringKind: WiringMCPStdio,
				Limits:           Limits{TimeoutMS: 3000, TermGraceMS: 300, MaxStdoutBytes: 1024, MaxStderrBytes: 1024},
				SubmissionWiring: map[string]any{"argv": []any{placeholderClientExecutable, marker}},
			}, SchemaBytes: []byte(`{"type":"object"}`), ServerBinary: cli, AttemptRoot: root}
			refusal := errors.New("catalog fixture entry refused")
			entries := 0
			var bound NativeOwnerBinding
			got, err := RunCatalogNativeAttemptV2(t.Context(), spec, func(attempt Attempt, assessment LaunchAssessment) (NativeOwnerBinding, error) {
				entries++
				if assessment != NativeCatalogLaunchAssessment() {
					t.Fatal("catalog launch claimed verified client configuration")
				}
				if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("catalog client ran before its binding")
				}
				if !allow {
					return NativeOwnerBinding{}, refusal
				}
				bound = NativeOwnerBinding{RunID: "controlled", AssignmentRef: "sha256:" + strings.Repeat("a", 64), AssignmentLength: 20, AttemptID: "catalog-fixture", AttemptNonce: attempt.Nonce, EntrySequence: 6, EntrySHA256: strings.Repeat("b", 64), RecipeID: NativeCatalogOwnerID}
				return bound, nil
			})
			if entries != 1 || got.RecipeAssessment == nil || *got.RecipeAssessment != NativeCatalogLaunchAssessment() || got.Evidence.EnvironmentMode != "inherited_unobserved" {
				t.Fatal("catalog assessment did not preserve unassessed inherited launch facts")
			}
			if !allow {
				if _, statErr := os.Lstat(marker); !errors.Is(err, refusal) || !errors.Is(statErr, os.ErrNotExist) || got.ScopedSupervisionJoined {
					t.Fatal("refused binding allowed a client effect")
				}
				return
			}
			if err != nil || !got.ScopedSupervisionJoined || got.Cleanup.Established() {
				t.Fatalf("catalog actor failed to join with limited scope: %v", err)
			}
			if body, err := os.ReadFile(marker); err != nil || string(body) != "selected-client-environment" {
				t.Fatalf("catalog client lost its inherited environment: %v", err)
			}
			if receipt, err := AdoptNativeOwnerReceipt(got.Attempt.EvidenceDir, bound, spec.Profile.ClientRef); err != nil || receipt.NonGroup != "unknown" {
				t.Fatalf("catalog owner lost the exact bounded receipt: %v", err)
			}
		})
	}
}

func TestPreparedNativeOwnerLaunch057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	for _, mode := range []string{"exact", "denied", "crossed"} {
		t.Run(mode, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			client, marker, entry := filepath.Join(root, "actor"), filepath.Join(root, "started"), filepath.Join(root, "durable-entry")
			body := []byte("#!/bin/sh\n[ -f \"$1\" ] || exit 19\nprintf '%s|%s' \"$CHORUS_CONTROLLED\" \"${CHORUS_AMBIENT:-absent}\" > \"$2\"\n")
			if err := os.WriteFile(client, body, 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CHORUS_AMBIENT", "never-forwarded")
			profile := LaunchProfile{ClientRef: "controlled", ClientExecutablePath: client, WiringKind: WiringMCPStdio,
				Limits:           Limits{TimeoutMS: 1800, TermGraceMS: 0, MaxStdoutBytes: 64, MaxStderrBytes: 64},
				SubmissionWiring: map[string]any{"argv": []any{placeholderClientExecutable, entry, marker}}}
			wiring, err := json.Marshal(profile.SubmissionWiring)
			if err != nil {
				t.Fatal(err)
			}
			helper, err := ObserveIdentity("/bin/sh")
			if err != nil {
				t.Fatal(err)
			}
			platform := nativeRecipePlatform{OS: "darwin", Arch: "arm64", Build: "fixture-controlled"}
			environment := []string{"CHORUS_CONTROLLED=explicit"}
			definition := nativeRecipeDefinition{id: "fixture-exact", facts: nativeRecipeFacts{platform: platform, executable: nativeRecipeFile{client, digestHex(body)},
				runtime: []nativeRecipeFile{{helper.Realpath, helper.ExecutableSHA256}}, config: []nativeRecipeFile{}, helpers: []nativeRecipeFile{}, arguments: []string{client, entry, marker}, environment: environment, wiring: profile.WiringKind + ":" + digestHex(wiring)}}
			plan := nativeRecipePreparation{known: definition, selected: nativeRecipeInputs{Platform: platform, Runtime: []string{"/bin/sh"}, Config: []string{}, Helpers: []string{}, Environment: environment}}
			entries := 0
			var bound NativeOwnerBinding
			plan.enter = func(a Attempt, got LaunchAssessment) (NativeOwnerBinding, error) {
				entries++
				if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("actor started before guarded entry")
				}
				if mode == "denied" {
					return NativeOwnerBinding{}, errors.New("controlled entry refused")
				}
				bound = nativeOwnerBindingFixture057()
				bound.AttemptNonce, bound.RecipeID = a.Nonce, got.RecipeID
				if mode == "crossed" {
					bound.RecipeID = "another-recipe"
					return bound, nil
				}
				f, err := os.OpenFile(entry, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
				if err != nil {
					return NativeOwnerBinding{}, err
				}
				_, e := f.WriteString(bound.EntrySHA256)
				return bound, errors.Join(e, f.Sync(), f.Close())
			}
			got, err := RunAttemptV2(t.Context(), AttemptSpec{Profile: profile, ServerBinary: cli, AttemptRoot: filepath.Join(root, "attempts"), SchemaBytes: []byte(`{"type":"object"}`), nativeRecipe: &plan})
			if entries != 1 || got.RecipeAssessment == nil || got.RecipeAssessment.Support != LaunchSupportScoped {
				t.Fatalf("wrong preparation evidence: %+v entries=%d err=%v", got.RecipeAssessment, entries, err)
			}
			if mode != "exact" {
				if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) || err == nil || got.Process != nil {
					t.Fatalf("denied or crossed entry yielded an effect: %v %v %+v", err, statErr, got.Process)
				}
				return
			}
			if err != nil || got.Process == nil || got.Process.ExitCode == nil || *got.Process.ExitCode != 0 || !got.ScopedSupervisionJoined || got.Cleanup.Established() {
				t.Fatalf("wrong exact scoped execution: %+v %v", got, err)
			}
			if content, e := os.ReadFile(marker); e != nil || string(content) != "explicit|absent" {
				t.Fatalf("wrong selected environment or no start: %q %v", content, e)
			}
			if receipt, e := AdoptNativeOwnerReceipt(got.Attempt.EvidenceDir, bound, profile.ClientRef); e != nil || receipt.Binding == nil || *receipt.Binding != bound {
				t.Fatalf("wrong bound launch receipt: %+v %v", receipt, e)
			}
		})
	}
}

func TestNativeOwnerReceiptAdoption057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	b := nativeOwnerBindingFixture057()
	req := darwinOwnerCase(t, "/bin/cat")
	environment := []string{}
	req.AttemptID, req.Binding, req.Environment = b.AttemptNonce, &b, &environment
	limits := Limits{TimeoutMS: 1800, TermGraceMS: 0, MaxStdoutBytes: 64, MaxStderrBytes: 64}
	result, err := runDarwinOwnedControlled(t.Context(), cli, req, limits, []byte("controlled-receipt"))
	if err != nil || !result.owner.Published || !result.ownerJoined {
		t.Fatalf("bound private owner did not publish its sample: %+v %v", result, err)
	}
	receipt, err := AdoptNativeOwnerReceipt(req.EvidenceDir, b, req.ClientRef)
	if err != nil || receipt.Binding == nil || *receipt.Binding != b || receipt.Trigger != "selected_exit" {
		t.Fatalf("bound owner receipt did not adopt: %+v %v", receipt, err)
	}
	path := filepath.Join(req.EvidenceDir, darwinObservationName)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stale := b
	stale.EntrySequence++
	if value, err := AdoptNativeOwnerReceipt(req.EvidenceDir, stale, req.ClientRef); err == nil || value.Binding != nil {
		t.Fatalf("stale entry obtained owner receipt: %+v %v", value, err)
	}
	if after, err := os.ReadFile(path); err != nil || string(before) != string(after) {
		t.Fatalf("mismatch damaged receipt: %v", err)
	}
	retained := filepath.Join(req.EvidenceDir, "retained-for-path-control")
	if err = os.Rename(path, retained); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(retained, path); err != nil {
		t.Fatal(err)
	}
	if value, err := AdoptNativeOwnerReceipt(req.EvidenceDir, b, req.ClientRef); err == nil || value.Binding != nil {
		t.Fatalf("symlink target obtained owner receipt: %+v %v", value, err)
	}
	if r, err := os.ReadFile(retained); err != nil || string(r) != string(before) {
		t.Fatalf("refusal lost retained body: %v", err)
	}
}

func TestDarwinOwnedController057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	limits := Limits{TimeoutMS: 1800, TermGraceMS: 0, MaxStdoutBytes: 5, MaxStderrBytes: 64}
	t.Run("private-mode-refuses-without-inherited-pipes", func(t *testing.T) {
		wire, err := darwinWireDeadline(time.Now().Add(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range []string{darwinOwnerMode, darwinAnchorMode} {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			cmd := exec.CommandContext(ctx, cli, mode, strconv.FormatInt(wire, 10))
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			err = cmd.Run()
			cancel()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Fatalf("private mode %s accepted or failed for wrong reason: %v", mode, err)
			}
		}
	})
	t.Run("normal-zero-grace", func(t *testing.T) {
		r := darwinOwnerCase(t, "/bin/cat")
		got, err := runDarwinOwnedControlled(t.Context(), cli, r, limits, []byte("proof-owned-bytes"))
		if err != nil || got.start != ownerKnownStarted || got.process.ExitCode == nil || *got.process.ExitCode != 0 || got.process.TimeLimitExceeded || !got.ownerJoined || !got.streamsJoined || !got.owner.Published || got.owner.Backstop || string(got.process.Stdout) != "proof" || !got.process.StdoutTruncated {
			t.Fatalf("normal owner and stream boundaries: %+v %v", got, err)
		}
		assertDarwinObservation(t, r, "selected_exit")
		// The accepted scoped receipt cannot be replaced by repeating an
		// observation into the same prepared directory.
		before, err := os.ReadFile(filepath.Join(r.EvidenceDir, darwinObservationName))
		if err != nil {
			t.Fatal(err)
		}
		got, err = runDarwinOwnedControlled(t.Context(), cli, r, limits, nil)
		after, readErr := os.ReadFile(filepath.Join(r.EvidenceDir, darwinObservationName))
		if err != nil || !got.owner.GroupSampled || got.owner.Published || readErr != nil || string(before) != string(after) {
			t.Fatalf("exclusive scoped receipt was not retained: %+v %v %v", got, err, readErr)
		}
	})
	t.Run("guard-refused", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "selected")
		r := darwinOwnerCase(t, "/bin/mkdir", marker)
		deny := errors.New("start guard denied")
		ctx := WithCleanupBoundary(t.Context(), CleanupBoundary{GuardStart: func(func() error) error { return deny }})
		got, err := runDarwinOwnedControlled(ctx, cli, r, limits, nil)
		if !errors.Is(err, deny) || got.start != ownerKnownNoStart || got.owner.Start != "not_started" || got.owner.Published || !got.ownerJoined {
			t.Fatalf("guard refusal not proved: %+v %v", got, err)
		}
		if _, err = os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("selected effect on refusal: %v", err)
		}
	})
	t.Run("one-ms-zero-grace", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "selected")
		r := darwinOwnerCase(t, "/bin/mkdir", marker)
		short := limits
		short.TimeoutMS = 1
		started := time.Now()
		got, _ := runDarwinOwnedControlled(t.Context(), cli, r, short, nil)
		if got.owner.Published || time.Since(started) > 250*time.Millisecond {
			t.Fatalf("fixed bound gained scope or extra wait: %+v", got)
		}
		if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("selected actor started after expired handshake: %v", err)
		}
	})
}

func darwinFixtureArgv(t *testing.T, role, path string) []string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return []string{self, "-test.run=^TestDarwinOwnerActor057$", "--", role, path}
}

// These are finite actors in the test binary only; none of these modes is
// implemented in the shipping CLI.
func TestDarwinOwnerActor057(t *testing.T) {
	n := len(os.Args)
	if n < 4 || os.Args[n-3] != "--" {
		return
	}
	role, path := os.Args[n-2], os.Args[n-1]
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(path, name), []byte(text), 0600); err != nil {
			os.Exit(81)
		}
	}
	switch role {
	case "waiting", "waiting-immediate-exit":
		term := make(chan os.Signal, 1)
		signal.Notify(term, syscall.SIGTERM)
		write("pid", strconv.Itoa(os.Getpid()))
		write("ready", "started")
		select {
		case <-term:
			write("settled", "term")
		case <-time.After(3 * time.Second):
			write("settled", "finite-backstop")
		}
		if role == "waiting-immediate-exit" {
			// This isolated actor models a client that exits on TERM. Go's
			// race-runtime exit delay would keep it alive past the grace period.
			syscall.Exit(0)
		}
		os.Exit(0)
	case "retained":
		args := darwinFixtureArgv(t, "outside", path)
		cmd := exec.Command(args[0], args[1:]...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Start(); err != nil {
			os.Exit(82)
		}
		for until := time.Now().Add(time.Second); time.Now().Before(until); {
			if _, err := os.Stat(filepath.Join(path, "outside-ready")); err == nil {
				os.Exit(7)
			}
			time.Sleep(time.Millisecond)
		}
		os.Exit(83)
	case "outside":
		write("outside-ready", "started")
		time.Sleep(900 * time.Millisecond)
		write("outside-returned", "outside survived")
		os.Exit(0)
	default:
		os.Exit(84)
	}
}

func TestDarwinOwnedExecutionDeadline057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	root := t.TempDir()
	r := darwinOwnerCase(t, darwinFixtureArgv(t, "waiting-immediate-exit", root)...)
	limits := Limits{TimeoutMS: 320, TermGraceMS: 300, MaxStdoutBytes: 64, MaxStderrBytes: 64}
	origin := time.Now()
	got, err := runDarwinOwnedControlled(t.Context(), cli, r, limits, nil)
	if err != nil || got.start != ownerKnownStarted || !got.process.TimeLimitExceeded || !got.owner.TimeExceeded || got.owner.Trigger != "execution_deadline" || !got.owner.Published || got.owner.Backstop || !got.ownerJoined || !got.streamsJoined || time.Since(origin) > time.Second {
		t.Fatalf("selected execution deadline did not settle within captured scope: %+v %v", got, err)
	}
	waitDarwinMarker(t, filepath.Join(root, "settled"), "term", time.Millisecond*50)
	assertDarwinObservation(t, r, "execution_deadline")
}

func TestDarwinOwnedRunningZeroGrace057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	root := t.TempDir()
	r := darwinOwnerCase(t, darwinFixtureArgv(t, "waiting", root)...)
	limits := Limits{TimeoutMS: 360, TermGraceMS: 0, MaxStdoutBytes: 64, MaxStderrBytes: 64}
	origin := time.Now()
	got, _ := runDarwinOwnedControlled(t.Context(), cli, r, limits, nil)
	if got.owner.Published || time.Since(origin) > 750*time.Millisecond {
		t.Fatalf("expired zero grace acquired scope or extended the operation: %+v", got)
	}
	waitDarwinMarker(t, filepath.Join(root, "ready"), "started", time.Millisecond*20)
	b, err := os.ReadFile(filepath.Join(root, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(string(b))
	if err != nil || pid <= 1 {
		t.Fatalf("invalid owned test identity: %q %v", b, err)
	}
	observed := false
	for end := time.Now().Add(time.Second); time.Now().Before(end); {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		raw, err := exec.CommandContext(ctx, "/bin/ps", "-p", strconv.Itoa(pid), "-o", "stat=").Output()
		cancel()
		var exit *exec.ExitError
		if (errors.As(err, &exit) && exit.ExitCode() == 1 && len(raw) == 0) || (err == nil && strings.HasPrefix(strings.TrimSpace(string(raw)), "Z")) {
			observed = true
			break
		}
		time.Sleep(time.Millisecond * 5)
	}
	if !observed {
		t.Fatal("best-effort stop after expiry did not settle the exact test actor")
	}
	if _, err = os.Stat(filepath.Join(r.EvidenceDir, darwinObservationName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired backstop earned a receipt: %v", err)
	}
}

func TestDarwinOwnedDeadlineReportLoss057(t *testing.T) {
	for _, test := range []struct {
		name                            string
		report, received, elapsed, want bool
		knowledge                       ownerStartKnowledge
	}{
		{"owner confirms execution deadline", true, true, true, true, ownerKnownStarted},
		{"owner confirms exit before delayed stream expiry", false, true, true, false, ownerKnownStarted},
		{"lost status after possible start and deadline", false, false, true, true, ownerStartUnknown},
		{"lost status after possible start before deadline", false, false, false, false, ownerStartUnknown},
		{"no release before deadline", false, false, true, false, ownerKnownNoStart},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := darwinSelectedTimeExceeded(darwinOwnerReport{TimeExceeded: test.report}, test.received, test.elapsed, test.knowledge); got != test.want {
				t.Fatalf("execution-deadline outcome %t, want %t", got, test.want)
			}
		})
	}
}

func TestDarwinOwnedSeparateExitAndStreams057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	root := t.TempDir()
	r := darwinOwnerCase(t, darwinFixtureArgv(t, "retained", root)...)
	limits := Limits{TimeoutMS: 350, TermGraceMS: 60, MaxStdoutBytes: 64, MaxStderrBytes: 64}
	got, err := runDarwinOwnedControlled(t.Context(), cli, r, limits, nil)
	if err != nil || got.start != ownerKnownStarted || got.process.ExitCode == nil || *got.process.ExitCode != 7 || got.process.TimeLimitExceeded || !got.owner.Published || !got.ownerJoined || got.streamsJoined {
		t.Fatalf("separate exit, scope and stream facts were collapsed: %+v %v", got, err)
	}
	assertDarwinObservation(t, r, "selected_exit")
	waitDarwinMarker(t, filepath.Join(root, "outside-returned"), "outside survived", time.Second)
}

func waitDarwinMarker(t *testing.T, path, value string, bound time.Duration) {
	t.Helper()
	deadline := time.Now().Add(bound)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil && string(b) == value {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("missing controlled witness %s (%q)", path, value)
}

func openDarwinControlledSession(t *testing.T, cli string, r darwinOwnerInvocation) *darwinOwnerSession {
	t.Helper()
	device, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer device.Close()
	execution, operation := time.Now().Add(4500*time.Millisecond), time.Now().Add(5*time.Second)
	exe, op, err := darwinWireBounds(execution, operation)
	if err != nil {
		t.Fatal(err)
	}
	r.Role, r.SenderPID, r.ExecutionNS, r.OperationNS, r.GraceNS = "owner", os.Getpid(), exe, op, int64(320*time.Millisecond)
	s, err := prepareDarwinOwner(cli, r, [3]*os.File{device, device, device})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.life.Close(); _ = s.status.Close(); _ = s.closeRelease() })
	if possible, err := s.grant(t.Context()); err != nil || !possible {
		t.Fatalf("controlled start could not be granted: %t %v", possible, err)
	}
	return s
}

func TestDarwinOwnerControllerLoss057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	n := len(os.Args)
	if n >= 4 && os.Args[n-3] == "--" && os.Args[n-2] == "controller" {
		root := os.Args[n-1]
		r := darwinOwnerCaseAt(t, root, darwinFixtureArgv(t, "waiting", root)...)
		s := openDarwinControlledSession(t, cli, r)
		_, _ = s.receive()
		_ = s.join()
		return
	}
	root := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, "-test.run=^TestDarwinOwnerControllerLoss057$", "--", "controller", root)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "CHORUS_DARWIN_T007_CLI=" + cli}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	joined := false
	defer func() {
		if !joined {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	waitDarwinMarker(t, filepath.Join(root, "ready"), "started", 2*time.Second)
	if err = cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	joined = true
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("controller loss not injected: %v", err)
	}
	waitDarwinMarker(t, filepath.Join(root, "settled"), "term", 2*time.Second)
	r := darwinOwnerInvocation{AttemptID: "controlled-057", ClientRef: "fixture", EvidenceDir: filepath.Join(root, "evidence")}
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if _, err = os.Stat(filepath.Join(r.EvidenceDir, darwinObservationName)); err == nil {
			assertDarwinObservation(t, r, "controller_eof")
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("scoped observation did not survive controller loss")
}

func TestDarwinOwnerLossNoScope057(t *testing.T) {
	cli := darwinOwnerCLI(t)
	root := t.TempDir()
	r := darwinOwnerCase(t, darwinFixtureArgv(t, "waiting", root)...)
	s := openDarwinControlledSession(t, cli, r)
	waitDarwinMarker(t, filepath.Join(root, "ready"), "started", 2*time.Second)
	if err := s.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	join := s.join()
	var exit *exec.ExitError
	if !errors.As(join, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("owner loss not injected: %v", join)
	}
	if _, err := s.receive(); err == nil {
		t.Fatal("dead owner yielded a valid live report")
	}
	waitDarwinMarker(t, filepath.Join(root, "settled"), "finite-backstop", 4*time.Second)
	if _, err := os.Stat(filepath.Join(r.EvidenceDir, darwinObservationName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owner loss yielded a scoped receipt: %v", err)
	}
}
