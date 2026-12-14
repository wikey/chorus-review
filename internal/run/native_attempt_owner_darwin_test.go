//go:build darwin && arm64 && cgo

package run

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func TestNativeRunOwnerHandoff057(t *testing.T) {
	cli := os.Getenv("CHORUS_DARWIN_T007_CLI")
	if cli == "" {
		t.Skip("exact linked Darwin CLI required")
	}
	for _, caseName := range []string{"durable-entry", "wrong-assignment", "platform-drift", "wrapper-result", "reopened-scope"} {
		t.Run(caseName, func(t *testing.T) {
			canonical := "request"
			if caseName == "reopened-scope" {
				captured := request.ExecutorRequestV8{RequestSchema: request.ExecutorRequestSchemaV8, Target: catalog.ResolvedTarget{TargetRef: "target", ClientRef: "controlled-run", Client: inference.LaunchProfile{ClientRef: "controlled-run"}}}
				bytes, err := json.Marshal(captured)
				if err != nil {
					t.Fatal(err)
				}
				canonical = string(bytes)
			}
			writer, reader, runDir, start := nativeAdmissionFixture057(t, canonical)
			actor, marker, logPath := filepath.Join(runDir, "actor"), filepath.Join(runDir, "actor-started"), filepath.Join(runDir, store.RunLogV2Name)
			body := []byte("#!/bin/sh\n/usr/bin/grep -q '\"native_entry\":\"darwin_owner_v1\"' \"$1\" || exit 51\nprintf started > \"$2\"\n")
			if err := os.WriteFile(actor, body, 0700); err != nil {
				t.Fatal(err)
			}
			depth := func(path string) inference.NativeRecipeFile {
				t.Helper()
				id, e := inference.ObserveIdentity(path)
				if e != nil {
					t.Fatal(e)
				}
				return inference.NativeRecipeFile{Path: id.Realpath, SHA256: id.ExecutableSHA256}
			}
			controls := map[string]any{}
			profile := inference.LaunchProfile{ClientRef: "controlled-run", ClientExecutablePath: actor, WiringKind: inference.WiringMCPStdio, ClientDeclaredControls: &controls,
				Limits:           inference.Limits{TimeoutMS: 2000, TermGraceMS: 0, MaxStdoutBytes: 64, MaxStderrBytes: 64},
				SubmissionWiring: map[string]any{"argv": []any{actor, logPath, marker}}}
			wiring, err := json.Marshal(profile.SubmissionWiring)
			if err != nil {
				t.Fatal(err)
			}
			platform := inference.NativeRecipePlatform{OS: "darwin", Arch: "arm64", Build: os.Getenv("CHORUS_DARWIN_TEST_BUILD")}
			if platform.Build == "" {
				t.Skip("expected native test build required")
			}
			if caseName == "platform-drift" {
				platform.Build += "-drift"
			}
			recipe := inference.NativeRecipe{ID: "fixture-exact", Platform: platform, Executable: inference.NativeRecipeFile{Path: actor, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(body))},
				Selected: inference.NativeRecipeInputs{Platform: platform, Runtime: []string{"/bin/sh"}, Config: []string{}, Helpers: []string{"/usr/bin/grep"}, Environment: []string{}},
				Runtime:  []inference.NativeRecipeFile{depth("/bin/sh")}, Config: []inference.NativeRecipeFile{}, Helpers: []inference.NativeRecipeFile{depth("/usr/bin/grep")},
				Arguments: []string{actor, logPath, marker}, Environment: []string{}, Wiring: fmt.Sprintf("%s:sha256:%x", profile.WiringKind, sha256.Sum256(wiring))}
			if caseName == "wrong-assignment" {
				start.assignment, err = reader.PutBlob([]byte("wrong"))
				if err != nil {
					t.Fatal(err)
				}
			}
			at := time.Unix(19, 0)
			schema := []byte(`{"type":"object"}`)
			entryCalls := 0
			enter := func(attempt inference.Attempt, assessment inference.LaunchAssessment) (inference.NativeOwnerBinding, error) {
				entryCalls++
				return enterPreparedNativeAttempt(writer, reader, runDir, at, start, attempt, assessment)
			}
			var got inference.AttemptResultV2
			var live *nativeDispatchPreparation
			if caseName == "wrapper-result" {
				digest, e := inference.ProfileDigest(profile)
				if e != nil {
					t.Fatal(e)
				}
				target := catalog.ResolvedTarget{TargetRef: start.target, ClientRef: profile.ClientRef, Client: profile, WiringKind: profile.WiringKind, ClientProfileSHA256: digest}
				envelope := request.ExecutorRequestV8{RequestSchema: request.ExecutorRequestSchemaV8, Target: target, ResponseContract: request.ResponseContract{GenerationProjection: &request.GenerationProjection{GenerationSchema: schema}}}
				live = &nativeDispatchPreparation{attempt: start.attempt, target: target.TargetRef, client: profile.ClientRef, request: start.request, recipe: recipe, enter: enter}
				var process store.ContentRef
				got, process, err = dispatchInferenceAttemptV2(context.WithValue(t.Context(), nativeDispatchPreparationKey{}, live), reader, target, envelope, []byte("request"), BundleBindingV1{}, start.attempt)
				if err != nil || !live.binding.Valid() || !live.supervisionJoined || got.Cleanup.Established() {
					t.Fatalf("wrapper lost independently scoped dispatch: %+v %v", live.binding, err)
				}
				record, e := readJSON[inferenceProcessRecordV2](reader, process)
				if e != nil || record.Process == nil || record.Nonce != got.Attempt.Nonce || record.Evidence.EnvironmentMode != "recipe_controlled" {
					t.Fatalf("wrapper did not capture result before scope admission: %+v %v", record, e)
				}
			} else {
				got, err = inference.RunPreparedNativeAttemptV2(t.Context(), inference.AttemptSpec{Profile: profile, ServerBinary: cli, AttemptRoot: reader.AttemptRoot(), SchemaBytes: schema}, recipe, enter)
			}
			if caseName == "platform-drift" {
				if _, e := os.Stat(marker); !errors.Is(e, os.ErrNotExist) || err != nil || got.Process != nil || got.RecipeAssessment == nil || entryCalls != 0 || got.RecipeAssessment.Facet != "platform" || got.RecipeAssessment.Support != inference.LaunchSupportUnassessed {
					t.Fatalf("caller claim masked executing platform drift: %+v %v %v", got.RecipeAssessment, err, e)
				}
				return
			}
			if caseName == "wrong-assignment" {
				if _, e := os.Stat(marker); !errors.Is(e, os.ErrNotExist) || err == nil || got.Process != nil {
					t.Fatalf("unexpected start on refusal: %+v %v %v", got.Process, err, e)
				}
				return
			}
			if err != nil || got.Process == nil || got.Process.ExitCode == nil || *got.Process.ExitCode != 0 || got.Cleanup.Established() || !got.ScopedSupervisionJoined {
				t.Fatalf("wanted an owned settled actor, not full cleanup: %+v %v", got, err)
			}
			if b, e := os.ReadFile(marker); e != nil || string(b) != "started" {
				t.Fatalf("selected start did not observe its entry: %q %v", b, e)
			}
			var scope nativeScopedObservation
			if caseName == "reopened-scope" {
				if err := writer.Close(); err != nil {
					t.Fatal(err)
				}
				writer, err = store.OpenRunWriter(runDir)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = writer.Close() })
				if err := writer.BindReopenedAuthority(reader); err != nil {
					t.Fatal(err)
				}
				if err := observeReopenedNativeScopes(t.Context(), writer, reader, runDir, at); err != nil {
					t.Fatal(err)
				}
				p, err := runLogProducerFor(writer, reader, runDir)
				if err != nil {
					t.Fatal(err)
				}
				fact := p.state.Attempts[start.attempt].nativeScope
				if fact == nil || fact.SupervisionJoined || p.restoredCleanupError(reader) == nil {
					t.Fatalf("raw observation lost or made an uncovered entry ready: %+v", fact)
				}
				scope = *fact
				path := filepath.Join(got.Attempt.EvidenceDir, "darwin-owner-observation.json")
				if err := os.Rename(path, path+".retained"); err != nil {
					t.Fatal(err)
				}
				if err := observeReopenedNativeScopes(t.Context(), writer, reader, runDir, at); err != nil || p.state.LastSequence != 7 {
					t.Fatalf("repeat scope observation mutated durable entry: %v", err)
				}
			} else if live != nil {
				scope, err = admitLiveNativeScope(writer, reader, runDir, at, live)
			} else {
				scope, err = admitPreparedNativeScope(writer, reader, runDir, at, start.attempt, profile.ClientRef)
			}
			if err != nil || scope.Binding.EntrySequence != 6 || scope.Binding.AttemptNonce != got.Attempt.Nonce || scope.SupervisionJoined != (live != nil) {
				t.Fatalf("actual receipt not admitted: %+v %v", scope, err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			projection, _, err := store.OpenReader(runDir)
			if err != nil {
				t.Fatal(err)
			}
			prefix, err := ReadReducedRunLogV2(projection, runDir)
			if err != nil || prefix.FirstUnreadable != nil || prefix.State.LastSequence != 7 {
				t.Fatalf("could not reopen typed authority: %+v %v", prefix.FirstUnreadable, err)
			}
			if value := prefix.State.Attempts[start.attempt].nativeScope; value == nil || *value != scope {
				t.Fatalf("scope readback differs: %+v", value)
			}
		})
	}
}
