package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

type progressBaselineCapture struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	Exit   int    `json:"exit"`
}

func captureProgressBaseline(ctx context.Context, argv ...string) progressBaselineCapture {
	var out, diag bytes.Buffer
	code := Run(ctx, argv, &out, &diag)
	return progressBaselineCapture{out.String(), diag.String(), code}
}

// Check the exact current pending locator against admitted log evidence before
// an oracle can replace it with a fixture-local spelling.
func checkProgressBaselinePending(t *testing.T, result map[string]any, scoped bool) string {
	t.Helper()
	dir, _ := result["run"].(string)
	r, _, err := store.OpenReader(dir)
	if err != nil {
		t.Fatal(err)
	}
	log, err := runpkg.ReadReducedRunLogV2(r, dir)
	if err != nil || log.FirstUnreadable != nil || log.State.PendingInteraction == nil {
		t.Fatalf("expected readable pending boundary: %v", err)
	}
	pending := log.State.PendingInteraction
	locator, err := r.BlobPath(pending.Brief)
	if err != nil || result["pending_interaction"] != locator {
		t.Fatalf("pending locator does not match admitted brief: %v", err)
	}
	if scoped {
		interaction := log.State.Interactions[pending.InteractionRef]
		if interaction.Recovery == nil || interaction.Recovery.RecoverySchema != "chorus-review.assignment-recovery-interaction.v2" || len(interaction.Recovery.Failures) != 1 || len(log.State.Attempts) != 1 {
			t.Fatal("expected admitted single-attempt scoped recovery")
		}
	}
	return locator
}

// The release banners are the only intentionally replaced stderr bytes here.
// Remove only the single, exact prefix for this invocation. Dedicated attached
// progress tests own the candidate's required progress and absence of banners.
func checkProgressBaseline(t *testing.T, got, want progressBaselineCapture, banner, run, pending, storage string) {
	t.Helper()
	got.Stderr = strings.TrimPrefix(got.Stderr, banner)
	if pending != "" {
		got.Stdout = strings.ReplaceAll(got.Stdout, pending, "/fixture/run/blobs/sha256/aa/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	}
	if run != "" {
		if !filepath.IsAbs(run) {
			t.Fatalf("invalid fixture run locator %q", run)
		}
		got.Stdout = strings.ReplaceAll(got.Stdout, run, "/fixture/run")
	}
	if storage != "" {
		got.Stderr = strings.ReplaceAll(got.Stderr, storage, "/fixture/storage")
	}
	if got != want {
		t.Fatalf("stream and exit baseline mismatch\nstdout got  %q\nstdout want %q\nstderr got  %q\nstderr want %q\nexit got %d want %d", got.Stdout, want.Stdout, got.Stderr, want.Stderr, got.Exit, want.Exit)
	}
}

func TestProgressReleaseBaseline(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux release oracle; scope disclosure has a separate native witness")
	}
	golden, err := os.ReadFile("testdata/progress/linux-v0.7.0.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]progressBaselineCapture
	if err := json.Unmarshal(golden, &want); err != nil || len(want) != 4 {
		t.Fatalf("invalid baseline file: %v", err)
	}
	const fresh = "dispatching selected targets\n"
	t.Run("storage_warning", func(t *testing.T) {
		root := t.TempDir()
		argv := stageIntakeCLI(t, root, "unavailable")
		storage := filepath.Join(root, "storage")
		if err := os.MkdirAll(storage, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(storage, 0755); err != nil {
			t.Fatal(err)
		}
		got := captureProgressBaseline(t.Context(), argv...)
		if got.Exit != 0 || !strings.Contains(got.Stderr, "warning: existing managed path "+storage+" has broader mode 0755; unchanged\n") {
			t.Fatalf("missing genuine storage warning: %+v", got)
		}
		if info, err := os.Stat(storage); err != nil || info.Mode().Perm() != 0755 {
			t.Fatalf("warning changed storage mode: %v", err)
		}
		validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", []byte(got.Stdout))
		result := decodeResult(t, []byte(got.Stdout))
		checkProgressBaseline(t, got, want["storage_warning"], fresh, result["run"].(string), "", storage)
	})
	t.Run("unavailable_source", func(t *testing.T) {
		root := t.TempDir()
		got := captureProgressBaseline(t.Context(), stageIntakeCLI(t, root, "unavailable")...)
		validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", []byte(got.Stdout))
		x := decodeResult(t, []byte(got.Stdout))
		if got.Exit != 0 || x["outcome"] != "succeeded" || x["status"] != "failed" || x["pending_interaction"] != nil {
			t.Fatalf("expected admitted failed run, not command failure: %+v", got)
		}
		r, _, err := store.OpenReader(x["run"].(string))
		if err != nil {
			t.Fatal(err)
		}
		log, err := runpkg.ReadReducedRunLogV2(r, x["run"].(string))
		if err != nil || log.FirstUnreadable != nil || len(log.State.Attempts) != 0 {
			t.Fatalf("missing source must not start an attempt: %v", err)
		}
		checkProgressBaseline(t, got, want["unavailable_source"], fresh, x["run"].(string), "", "")
	})
	t.Run("interrupted_before_dispatch", func(t *testing.T) {
		argv := append([]string{"sing"}, fixtureArgs(t, t.TempDir(), "sleep")...)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		got := captureProgressBaseline(ctx, argv...)
		if got.Exit != 130 || got.Stdout != "" || !strings.Contains(got.Stderr, "interrupted after bounded cleanup\n") {
			t.Fatalf("incorrect interrupted result: %+v", got)
		}
		checkProgressBaseline(t, got, want["interrupted_before_dispatch"], fresh, "", "", "")
	})
	t.Run("pending_report_failure", func(t *testing.T) {
		argv := append([]string{"sing"}, fixtureArgs(t, t.TempDir(), "malformed")...)
		first := captureProgressBaseline(t.Context(), argv...)
		if first.Exit != 0 {
			t.Fatalf("seed did not reach a boundary: %+v", first)
		}
		initial := decodeResult(t, []byte(first.Stdout))
		pending := checkProgressBaselinePending(t, initial, false)
		dir, report := initial["run"].(string), initial["report"].(string)
		if err := os.Remove(report); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(report, 0700); err != nil {
			t.Fatal(err)
		}
		got := captureProgressBaseline(t.Context(), "sing", "--run", dir)
		validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", []byte(got.Stdout))
		result := decodeResult(t, []byte(got.Stdout))
		if got.Exit != 1 || result["outcome"] != "failed" || result["failure_code"] != "report_publish_failed" || result["report"] != nil || checkProgressBaselinePending(t, result, false) != pending {
			t.Fatalf("failed report replacement lost pending evidence: %+v", got)
		}
		checkProgressBaseline(t, got, want["pending_report_failure"], "continuing captured run\n", dir, pending, "")
	})
}

func TestProgressReleaseNativeDisclosure(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("requires the native Darwin arm64 scoped owner")
	}
	argv := append([]string{"sing"}, fixtureArgs(t, t.TempDir(), "malformed")...)
	got := captureProgressBaseline(t.Context(), argv...)
	if got.Exit != 0 {
		t.Fatalf("native seed did not reach a boundary: %+v", got)
	}
	validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", []byte(got.Stdout))
	x := decodeResult(t, []byte(got.Stdout))
	checkProgressBaselinePending(t, x, true)
	view, err := runpkg.ReadNativeRecoveryView(x["run"].(string))
	if err != nil || view == nil || len(view.Outstanding) != 1 || view.Disclosure == nil || !view.Disclosure.RiskMatches {
		t.Fatalf("no admitted scoped disclosure: %v", err)
	}
	var actual struct {
		Native json.RawMessage `json:"native_recovery"`
	}
	if err := json.Unmarshal([]byte(got.Stdout), &actual); err != nil {
		t.Fatal(err)
	}
	native, err := json.Marshal(view)
	if err != nil || !bytes.Equal(actual.Native, native) || !strings.HasSuffix(got.Stdout, "}\n") {
		t.Fatalf("stdout changed exact admitted native payload or framing: %v", err)
	}
	golden, err := os.ReadFile("testdata/progress/darwin-arm64-v0.7.0-assignment.txt")
	if err != nil {
		t.Fatal(err)
	}
	// Fill only digest locators, from the held briefing and assigned attempt
	// as authenticated above. All other diagnostic bytes are fixed.
	want := strings.NewReplacer("{wave}", view.Outstanding[0].Wave.BlobRef, "{assignment}", view.Outstanding[0].Assignment.BlobRef, "{brief}", view.Disclosure.Brief.BlobRef).Replace(string(golden))
	if diag := strings.TrimPrefix(got.Stderr, "dispatching selected targets\n"); diag != want {
		t.Fatalf("native disclosure changed\ngot  %q\nwant %q", diag, want)
	}
}
