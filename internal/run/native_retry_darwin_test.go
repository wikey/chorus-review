//go:build darwin && arm64 && cgo

package run

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

func TestScopedRetryLinkedActor057(t *testing.T) {
	cli, build := os.Getenv("CHORUS_DARWIN_T007_CLI"), os.Getenv("CHORUS_DARWIN_TEST_BUILD")
	if cli == "" || build == "" {
		t.Skip("exact linked Darwin CLI and OS build required")
	}
	testScopedRetryDurableGate057(t, func(t *testing.T, w *store.RunWriter, r *store.Store, dir string, at time.Time, entry preparedNativeAttemptStart, _ inference.Attempt, assessment inference.LaunchAssessment) (inference.NativeOwnerBinding, error) {
		actor, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		identity, err := inference.ObserveIdentity(actor)
		if err != nil {
			t.Fatal(err)
		}
		marker := filepath.Join(dir, "scoped-retry-start")
		argv := []string{actor, "-test.run=^TestNativeScopedSubmissionActor057$", "--", "scoped-actor", "{evidence_dir}", "{nonce}", "{schema_sha256}", marker, "-", "normal"}
		args := make([]any, len(argv))
		for i, arg := range argv {
			args[i] = arg
		}
		profile := inference.LaunchProfile{ClientRef: "retry-fixture", ClientExecutablePath: actor, WiringKind: inference.WiringMCPStdio,
			Limits: inference.Limits{TimeoutMS: 3000, TermGraceMS: 100, MaxStdoutBytes: 1024, MaxStderrBytes: 1024}, SubmissionWiring: map[string]any{"argv": args}}
		wiring, err := json.Marshal(profile.SubmissionWiring)
		if err != nil {
			t.Fatal(err)
		}
		recipe := inference.NativeRecipe{ID: assessment.RecipeID, Platform: inference.NativeRecipePlatform{OS: "darwin", Arch: "arm64", Build: build}, Executable: inference.NativeRecipeFile{Path: identity.Realpath, SHA256: identity.ExecutableSHA256},
			Selected: inference.NativeRecipeInputs{Runtime: []string{}, Config: []string{}, Helpers: []string{}, Environment: []string{}}, Runtime: []inference.NativeRecipeFile{}, Config: []inference.NativeRecipeFile{}, Helpers: []inference.NativeRecipeFile{}, Arguments: argv, Environment: []string{}, Wiring: fmt.Sprintf("%s:sha256:%x", profile.WiringKind, sha256.Sum256(wiring))}
		var owner inference.NativeOwnerBinding
		got, err := inference.RunPreparedNativeAttemptV2(t.Context(), inference.AttemptSpec{Profile: profile, ServerBinary: cli, AttemptRoot: r.AttemptRoot(), SchemaBytes: []byte(`{"type":"object"}`)}, recipe,
			func(attempt inference.Attempt, newAssessment inference.LaunchAssessment) (inference.NativeOwnerBinding, error) {
				var e error
				owner, e = enterPreparedNativeAttempt(w, r, dir, at, entry, attempt, newAssessment)
				return owner, e
			})
		if err != nil || got.Outcome != inference.OutcomeAccepted || got.Process == nil || !got.Process.Started || string(got.Admitted.Content) != "{}" {
			t.Fatalf("admitted retry did not start exactly through the bound native owner: %+v %v", got, err)
		}
		if body, e := os.ReadFile(marker); e != nil || string(body) != "started" {
			t.Fatalf("missing exact selected effect: %q %v", body, e)
		}
		return owner, nil
	})
}
