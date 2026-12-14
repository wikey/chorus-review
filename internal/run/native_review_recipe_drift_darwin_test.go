//go:build darwin && arm64 && cgo

package run

import (
	"errors"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/wikey/chorus-review/internal/inference"
)

// Exercise both fixture launch definitions through native preparation without
// entering a writer or starting an owner. The files stand in for vendor bytes.
func TestNativeReviewPreparedDrift057(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(path string, wire []byte, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, wire, mode); err != nil {
			t.Fatal(err)
		}
	}
	marked := filepath.Join(root, "unexpected-start")
	stub := []byte("#!/bin/sh\nprintf 'unexpected start\\n' > '" + marked + "'\nexit 91\n")
	pin := func(path string, data []byte, mode os.FileMode) inference.NativeRecipeFile {
		t.Helper()
		write(path, data, mode)
		return inference.NativeRecipeFile{Path: path, SHA256: "sha256:" + nativeReviewHex(data)}
	}
	assets := nativeReviewAssetSet{root: filepath.Join(root, "sealed"), files: map[string]inference.NativeRecipeFile{}, order: []string{"claude/claude", "node/bin/node", fixturePiEntry, "pi/package-lock.json"}}
	for _, name := range assets.order {
		assets.files[name] = pin(filepath.Join(assets.root, name), stub, 0700)
	}
	server := pin(filepath.Join(root, "driver", "bin", "controller"), stub, 0700)
	shim := pin(filepath.Join(root, "driver", "share", "extension.mjs"), stub, 0600)
	for _, tc := range []struct {
		name     string
		protocol nativeReviewProtocol
	}{{"pi", piReviewProtocol}, {"claude", claudeReviewProtocol}} {
		t.Run(tc.name, func(t *testing.T) {
			keyName := "OPENAI_API_KEY"
			if tc.protocol == claudeReviewProtocol {
				keyName = "ANTHROPIC_API_KEY"
			}
			t.Setenv(keyName, nativeReviewFixtureKey)
			caseDir := filepath.Join(root, tc.name)
			control, err := prepareNativeReviewFixtureControl(tc.protocol, assets, caseDir, netip.MustParseAddrPort("127.0.0.1:22442"), server, shim)
			if err != nil {
				t.Fatal(err)
			}
			for path, wire := range control.settings {
				write(path, wire, 0600)
			}
			spec := inference.AttemptSpec{
				Profile: control.profile, ServerBinary: server.Path, ForwarderShim: shim.Path, AttemptRoot: filepath.Join(caseDir, "attempts"),
				SchemaBytes: []byte(`{"type":"object"}`), RenderedPrompt: []byte("preparation-only fixture"),
			}
			noEntry := errors.New("test refused to write a native entry")
			check := func(t *testing.T, spec inference.AttemptSpec, recipe inference.NativeRecipe, want inference.LaunchAssessment) {
				t.Helper()
				calls := 0
				got, err := inference.RunPreparedNativeAttemptV2(t.Context(), spec, recipe, func(a inference.Attempt, s inference.LaunchAssessment) (inference.NativeOwnerBinding, error) {
					calls++
					if a.Nonce == "" || s != want {
						t.Errorf("admission callback saw an incorrect assessment: %+v", s)
					}
					return inference.NativeOwnerBinding{}, noEntry
				})
				if got.RecipeAssessment == nil || *got.RecipeAssessment != want || got.Process != nil || got.ScopedSupervisionJoined || got.Attempt.Nonce == "" {
					t.Fatalf("unexpected preparation: assessment=%+v process=%t joined=%t error=%v", got.RecipeAssessment, got.Process != nil, got.ScopedSupervisionJoined, err)
				}
				if want.Support == inference.LaunchSupportScoped {
					if calls != 1 || !errors.Is(err, noEntry) {
						t.Fatalf("exact recipe did not reach one refused entry: calls=%d err=%v", calls, err)
					}
				} else if calls != 0 || err != nil || got.Outcome != inference.OutcomeLaunchRefused {
					t.Fatalf("changed recipe reached entry: calls=%d outcome=%s err=%v", calls, got.Outcome, err)
				}
				if _, err := os.Lstat(marked); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("inert executable marker is no longer absent: %v", err)
				}
			}
			scoped := inference.LaunchAssessment{RecipeID: control.recipe.ID, Support: inference.LaunchSupportScoped}
			check(t, spec, control.recipe, scoped)
			t.Run("missing-credential-refuses-entry", func(t *testing.T) {
				t.Setenv(keyName, "")
				got, err := inference.RunPreparedNativeAttemptV2(t.Context(), spec, control.recipe, func(inference.Attempt, inference.LaunchAssessment) (inference.NativeOwnerBinding, error) {
					t.Error("missing credential reached entry")
					return inference.NativeOwnerBinding{}, noEntry
				})
				if err != nil || got.RecipeAssessment == nil || *got.RecipeAssessment != scoped || got.Outcome != inference.OutcomeLaunchRefused || got.Process != nil {
					t.Fatal("missing credential changed the local assessment or obtained launch data")
				}
			})
			changed := func(facet string) inference.LaunchAssessment {
				return inference.LaunchAssessment{Support: inference.LaunchSupportUnassessed, Facet: facet}
			}
			changedFile := func(facet, path string, original []byte, mode os.FileMode) {
				t.Run(facet, func(t *testing.T) {
					write(path, slices.Concat(original, []byte("\n# changed\n")), mode)
					t.Cleanup(func() { write(path, original, mode) })
					check(t, spec, control.recipe, changed(facet))
				})
			}
			changedFile("executable", control.profile.ClientExecutablePath, stub, 0700)
			if tc.protocol == piReviewProtocol {
				changedFile("runtime", assets.files[fixturePiEntry].Path, stub, 0700)
				t.Run("runtime-tree-assessment", func(t *testing.T) {
					tree := filepath.Join(caseDir, "sealed-tree")
					entry := filepath.Join(tree, "entry.js")
					body := []byte("pinned runtime fixture")
					write(entry, body, 0600)
					recipe := control.recipe
					recipe.Selected.RuntimeTreePath = tree
					recipe.RuntimeTree = inference.NativeRuntimeTree{
						Root: tree, ShapeSHA256: "sha256:" + nativeReviewHex([]byte("f\tentry.js\t\n")),
						ContentsSHA256: "sha256:" + nativeReviewHex([]byte("entry.js\t"+nativeReviewHex(body)+"\n")),
					}
					check(t, spec, recipe, scoped)
					write(entry, []byte("changed bytes"), 0600)
					check(t, spec, recipe, changed("runtime"))
					write(entry, body, 0600)
					write(filepath.Join(tree, "unexpected.js"), []byte("not an admitted source"), 0600)
					check(t, spec, recipe, changed("runtime"))
				})
			}
			setting := control.recipe.Config[0].Path
			changedFile("configuration", setting, control.settings[setting], 0600)
			changedFile("helpers", server.Path, stub, 0700)
			t.Run("selected-controller-path", func(t *testing.T) {
				effective := spec
				effective.ServerBinary = pin(filepath.Join(root, "driver", "bin", "different-controller"), stub, 0700).Path
				check(t, effective, control.recipe, changed("helpers"))
			})
			if tc.protocol == piReviewProtocol {
				t.Run("selected-forwarder-path", func(t *testing.T) {
					effective := spec
					effective.ForwarderShim = pin(filepath.Join(root, "driver", "share", "different-extension.mjs"), stub, 0600).Path
					check(t, effective, control.recipe, changed("helpers"))
				})
			}
			t.Run("unavailable-configuration", func(t *testing.T) {
				if err := os.Remove(setting); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { write(setting, control.settings[setting], 0600) })
				check(t, spec, control.recipe, inference.LaunchAssessment{Support: inference.LaunchSupportUnobserved, Facet: "configuration"})
			})
			t.Run("environment", func(t *testing.T) {
				effective := control.recipe
				effective.Selected.Environment = slices.Clone(effective.Selected.Environment)
				effective.Selected.Environment[3] = "LC_ALL=POSIX"
				check(t, spec, effective, changed("environment"))
			})
			t.Run("arguments", func(t *testing.T) {
				effective := spec
				effective.Profile.SubmissionWiring = maps.Clone(spec.Profile.SubmissionWiring)
				argv := slices.Clone(spec.Profile.SubmissionWiring["argv"].([]any))
				argv[len(argv)-1] = "changed-argument"
				effective.Profile.SubmissionWiring["argv"] = argv
				check(t, effective, control.recipe, changed("arguments"))
			})
			t.Run("wiring", func(t *testing.T) {
				effective := spec
				effective.Profile.SubmissionWiring = maps.Clone(spec.Profile.SubmissionWiring)
				effective.Profile.SubmissionWiring["stdin_source"] = "executor_request"
				check(t, effective, control.recipe, changed("wiring"))
			})
			check(t, spec, control.recipe, scoped)
		})
	}
}
