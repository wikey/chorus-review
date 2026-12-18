package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wikey/chorus-review/internal/progress"
	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

type boundaryProgressSink struct {
	stderr *bytes.Buffer
	frames []string
	onLine func(string)
	closed bool
}

func (s *boundaryProgressSink) Close() { s.closed = true }

func (s *boundaryProgressSink) TryFrame(frame string) bool {
	if s.closed {
		panic("progress after close")
	}
	s.frames = append(s.frames, frame)
	s.stderr.WriteString(frame)
	if s.onLine != nil {
		s.onLine(frame)
	}
	return true
}

func captureBoundaryProgress(ctx context.Context, argv []string, enabled bool, onLine func(string)) (progressBaselineCapture, []string) {
	var out, stderr bytes.Buffer
	sink := &boundaryProgressSink{stderr: &stderr, onLine: onLine}
	var session *progress.Session
	if enabled {
		session = progress.New(sink)
		ctx = runpkg.WithAttachedProgress(ctx, session)
	}
	code := Run(ctx, argv, &out, &stderr)
	session.Close()
	return progressBaselineCapture{Stdout: out.String(), Stderr: stderr.String(), Exit: code}, sink.frames
}

func TestProgressEndBoundaryAndDiagnosticSeparation(t *testing.T) {
	const wait = "Waiting for your decision · Framing input\n"
	for _, failReport := range []bool{false, true} {
		name := "successful report"
		if failReport {
			name = "fresh closure then report failure"
		}
		t.Run(name, func(t *testing.T) {
			activateInstalledTestBundle(t)
			root := t.TempDir()
			installUserConfig(t, root, directCatalogYAML("/forbidden/external-client", []string{"generalist-primary"}))
			bundle := writeManagedFixtureReviewBundle(t, root)
			initial := []string{"sing", "--profile", "aria-fixture", "--focus", "design-review-fixture", "--review-bundle", bundle, "--catalog", "fixture"}
			capture, frames := captureBoundaryProgress(t.Context(), initial, true, func(line string) {
				if !failReport || !strings.HasPrefix(line, "Review complete · ") {
					return
				}
				storage := filepath.Join(root, "storage")
				dirs, err := os.ReadDir(storage)
				if err != nil || len(dirs) != 1 {
					t.Fatalf("fixture expected one run at closure: %v %v", dirs, err)
				}
				path := filepath.Join(storage, dirs[0].Name())
				reader, _, err := store.OpenReader(path)
				if err != nil {
					t.Fatal(err)
				}
				log, err := runpkg.ReadReducedRunLogV2(reader, path)
				if err != nil || log.FirstUnreadable != nil || log.State.Steps["review_completion"].Status != "closed" {
					t.Fatalf("line before durable closure: %v %v", err, log.FirstUnreadable)
				}
				if err := os.Mkdir(filepath.Join(path, "report.md"), 0700); err != nil {
					t.Fatal(err)
				}
			})
			x := decodeResult(t, []byte(capture.Stdout))
			path := x["run"].(string)
			before := (&boundaryJourney{t: t, path: path}).boundary("framing", "framing_input", "framing_input")
			reader, _, err := store.OpenReader(path)
			if err != nil {
				t.Fatal(err)
			}
			brief, err := reader.BlobPath(before.PendingInteraction.Brief)
			if err != nil || x["pending_interaction"] != brief || before.ReviewControl.CompletedReviewRef == nil || before.ReviewControl.ApprovedReviewRecordRef != nil {
				t.Fatalf("result did not preserve factual closure and exact interaction: %v", err)
			}
			if strings.Count(strings.Join(frames, ""), "Review complete · ") != 1 || strings.Contains(capture.Stderr, "Run complete") {
				t.Fatalf("missing once-only Review fact or false terminal success: %q", capture.Stderr)
			}
			if failReport {
				i := strings.Index(capture.Stderr, "Review complete · ")
				r := strings.Index(capture.Stderr, "sing: report publication failed:")
				if capture.Exit != 1 || x["report"] != nil || x["failure_code"] != reportPublishFailedCode || r <= i || strings.Contains(capture.Stderr, "Waiting for your decision") {
					t.Fatalf("incorrect fresh report refusal: %+v", capture)
				}
				if runtime.GOOS == "linux" {
					const fresh = "design-review-fixture · aria-fixture\n\nReview · 1 call planned\n  Generalist — generalist-primary\n\n" +
						"1/1 settled · Generalist — response accepted\n\nReview complete · responses accepted for 1 of 1 role\n"
					if strings.Join(frames, "") != fresh || !strings.HasPrefix(capture.Stderr, fresh) {
						t.Fatalf("wrong progress before a fresh report failure: %q", capture.Stderr)
					}
					// The fresh-stage fault and re-entry fault have different
					// histories but the same released failure wire variant.
					want := readLinuxProgressOracle(t)["pending_report_failure"]
					ordinary := capture
					ordinary.Stderr = strings.TrimPrefix(capture.Stderr, fresh)
					checkProgressBaseline(t, ordinary, want, "", path, brief, "")
				}
			} else if capture.Exit != 0 || x["report"] != filepath.Join(path, "report.md") || !strings.HasSuffix(capture.Stderr, wait) {
				t.Fatalf("incorrect successful return: %+v", capture)
			}
			logPath := filepath.Join(path, store.RunLogV2Name)
			log, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			argv := []string{"sing", "--run", path}
			observed, frames := captureBoundaryProgress(t.Context(), argv, true, nil)
			plain, _ := captureBoundaryProgress(t.Context(), argv, false, nil)
			if observed.Stdout != plain.Stdout || observed.Exit != plain.Exit || (failReport && (len(frames) != 0 || observed.Stderr != plain.Stderr)) || (!failReport && (strings.Join(frames, "") != wait || observed.Stderr != plain.Stderr+wait)) {
				t.Fatalf("re-entry replayed Review or changed baseline streams:\nobserved=%+v\nplain=%+v", observed, plain)
			}
			after, err := os.ReadFile(logPath)
			if err != nil || !bytes.Equal(log, after) {
				t.Fatalf("rendering changed the admitted prefix: %v", err)
			}
			validateCLIJSON(t, "../../schemas/command-result-v2.schema.json", []byte(capture.Stdout))
		})
	}

	t.Run("terminal completion after report and stdout", func(t *testing.T) {
		argv := append([]string{"sing"}, fixtureArgs(t, t.TempDir(), "review")...)
		var stderr, out bytes.Buffer
		sink := &boundaryProgressSink{stderr: &stderr, onLine: func(line string) {
			if line != "Run complete\n" {
				return
			}
			wire := decodeResult(t, out.Bytes())
			report, ok := wire["report"].(string)
			if !ok || len(readReport(t, report)) == 0 || wire["status"] != "terminal" || wire["pending_interaction"] != nil {
				t.Fatalf("terminal marker preceded successful publication and the exact result: %v", wire)
			}
		}}
		display := progress.New(sink)
		defer display.Close()
		if code := Run(runpkg.WithAttachedProgress(t.Context(), display), argv, &out, &stderr); code != 0 || !strings.HasSuffix(stderr.String(), "Run complete\n") || strings.Count(stderr.String(), "Review complete · ") != 1 {
			t.Fatalf("terminal progress missing or repeated: exit=%d stderr=%q", code, stderr.String())
		}
	})

	t.Run("interrupted without a final marker", func(t *testing.T) {
		argv := append([]string{"sing"}, fixtureArgs(t, t.TempDir(), "sleep")...)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		got, frames := captureBoundaryProgress(ctx, argv, true, nil)
		if got.Exit != 130 || got.Stdout != "" || !strings.HasSuffix(got.Stderr, "interrupted after bounded cleanup\n") || strings.Contains(strings.Join(frames, ""), "complete") || strings.Contains(strings.Join(frames, ""), "Waiting") {
			t.Fatalf("incorrect interrupted composition: %+v", got)
		}
		quietArgv := append(append([]string{}, argv...), "--quiet")
		quiet, quietFrames := captureBoundaryProgress(ctx, quietArgv, true, nil)
		if quiet != got || len(quietFrames) != 0 || len(frames) != 0 {
			t.Fatalf("interruption changed with --quiet: enabled=%+v quiet=%+v", got, quiet)
		}
		if runtime.GOOS == "linux" {
			checkProgressBaseline(t, got, readLinuxProgressOracle(t)["interrupted_before_dispatch"], "", "", "", "")
		}
	})

	t.Run("admitted failed run with unchanged warning", func(t *testing.T) {
		root := t.TempDir()
		argv := stageIntakeCLI(t, root, "unavailable")
		storage := filepath.Join(root, "storage")
		if err := os.MkdirAll(storage, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(storage, 0755); err != nil {
			t.Fatal(err)
		}
		got, frames := captureBoundaryProgress(t.Context(), argv, true, nil)
		data := decodeResult(t, []byte(got.Stdout))
		warning := "warning: existing managed path " + storage + " has broader mode 0755; unchanged\n"
		if got.Exit != 0 || data["status"] != "failed" || data["outcome"] != "succeeded" || !strings.HasSuffix(got.Stderr, warning) || len(frames) != 0 {
			t.Fatalf("failed run lost its ordinary result and diagnostic: %+v", got)
		}
		if runtime.GOOS == "linux" {
			checkProgressBaseline(t, got, readLinuxProgressOracle(t)["storage_warning"], "", data["run"].(string), "", storage)
		}
	})
}

func TestProgressBoundaryDoesNotReadCompetingCheckpoint(t *testing.T) {
	j := startBoundaryJourney(t, "aria-fixture", "design-review-fixture", nil)
	old, err := (runpkg.Service{}).ContinueNativeCLI(t.Context(), j.path)
	if err != nil || old.PendingInteraction == nil || old.AttachedBoundary.Decision != progress.FramingInput {
		t.Fatalf("fixture did not hold Framing input: %+v %v", old, err)
	}
	// Competing writer advances the run after the command returns its held
	// result and before its CLI report/rendering consumes that result.
	j.answerDefault("framing-input")
	j.boundary("framing", "framing_questions", "framing_questions")
	next, err := (runpkg.Service{}).ContinueNativeCLI(t.Context(), j.path)
	if err != nil || next.PendingInteraction == nil || *next.PendingInteraction == *old.PendingInteraction || next.AttachedBoundary.Decision != progress.FramingQuestions {
		t.Fatalf("fixture did not advance to a distinct checkpoint: %+v %v", next, err)
	}
	var stdout, stderr bytes.Buffer
	sink := &boundaryProgressSink{stderr: &stderr}
	display := progress.New(sink)
	ctx := runpkg.WithAttachedProgress(t.Context(), display)
	if exit := emitSuccess(ctx, old, &stdout, &stderr); exit != 0 {
		t.Fatalf("exit=%d stderr=%q", exit, stderr.String())
	}
	wire := decodeResult(t, stdout.Bytes())
	if wire["pending_interaction"] != *old.PendingInteraction || stderr.String() != "Waiting for your decision · Framing input\n" {
		t.Fatalf("display consulted a newer checkpoint: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
	stderr.Reset()
	if exit := emitSuccess(ctx, old, refusedBoundaryResult{}, &stderr); exit != 1 || stderr.String() != "sing result: synthetic stdout refusal\n" {
		t.Fatalf("successful wait announced after result refusal: exit=%d stderr=%q", exit, stderr.String())
	}
	display.Close()
	display.Mark(progress.Milestone{Kind: progress.RunComplete})
	if !sink.closed || len(sink.frames) != 1 {
		t.Fatal("return session did not close without a late progress frame")
	}
}

func TestProgressScopedNativeReturnKeepsDisclosure(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("the fixture requires the real Darwin arm64 scoped owner")
	}
	args := append([]string{"sing"}, fixtureArgs(t, t.TempDir(), "malformed")...)
	initial, _ := captureBoundaryProgress(t.Context(), args, false, nil)
	if initial.Exit != 0 {
		t.Fatalf("scoped fixture failed: %+v", initial)
	}
	x := decodeResult(t, []byte(initial.Stdout))
	assertProgressNativePendingPair(t, x["run"].(string), "Assignment recovery", "assignment_recovery")
}

// Used only on an admitted scoped return, including the real Darwin onward
// fixture. Compare the exact existing stream and held result, not reconstructed
// native text or a label obtained from an independently refreshed report.
func assertProgressNativePendingPair(t *testing.T, path, label, kind string) {
	t.Helper()
	args := []string{"sing", "--run", path}
	plain, _ := captureBoundaryProgress(t.Context(), args, false, nil)
	observed, frames := captureBoundaryProgress(t.Context(), args, true, nil)
	var result struct {
		Pending *string `json:"pending_interaction"`
		Native  struct {
			Disclosure struct {
				Kind        string           `json:"kind"`
				Interaction string           `json:"interaction_ref"`
				Brief       store.ContentRef `json:"brief"`
			} `json:"pending_disclosure"`
		} `json:"native_recovery"`
	}
	state := readState(t, path)
	if err := json.Unmarshal([]byte(plain.Stdout), &result); err != nil || plain.Exit != 0 || result.Pending == nil || state.PendingInteraction == nil || result.Native.Disclosure.Kind != kind || result.Native.Disclosure.Interaction != state.PendingInteraction.InteractionRef || result.Native.Disclosure.Brief != state.PendingInteraction.Brief {
		t.Fatalf("fixture did not return the exact native disclosure: %+v %v", plain, err)
	}
	first := strings.Index(plain.Stderr, "native uncertainty:")
	if first < 0 {
		first = strings.Index(plain.Stderr, "native choice:")
	}
	wait := "Waiting for your decision · " + label + "\n"
	if first < 0 || len(frames) != 1 || frames[0] != wait || observed.Exit != plain.Exit || observed.Stdout != plain.Stdout || observed.Stderr != plain.Stderr[:first]+wait+plain.Stderr[first:] {
		t.Fatalf("progress did not precede the unchanged native disclosure: observed=%+v plain=%+v", observed, plain)
	}
}

type refusedBoundaryResult struct{}

var _ io.Writer = refusedBoundaryResult{}

func (refusedBoundaryResult) Write([]byte) (int, error) {
	return 0, errors.New("synthetic stdout refusal")
}
