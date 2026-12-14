package bundle

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

func manifestPin(data []byte) string {
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum)
}

func TestDecodePinnedManifestRetainsStructuralChecks(t *testing.T) {
	manifest := validManifest()
	manifest.SourceLayoutSHA256 = strings.Repeat("a", 64)
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeManifest(data); err == nil {
		t.Fatal("fresh admission accepted a different layout")
	}
	if _, err := DecodePinnedManifest(data, manifestPin(data)); err != nil {
		t.Fatal(err)
	}
	for _, pin := range []string{"", "sha256:" + manifestPin(data), strings.Repeat("g", 64), strings.Repeat("b", 64)} {
		if _, err := DecodePinnedManifest(data, pin); err == nil {
			t.Fatalf("invalid/foreign pin accepted: %q", pin)
		}
	}
	if _, err := DecodePinnedManifest(append(append([]byte{}, data...), '\n'), manifestPin(data)); err == nil {
		t.Fatal("same meaning with different bytes accepted")
	}
	for name, mutate := range map[string]func(*ManifestV2){
		"schema":          func(m *ManifestV2) { m.Schema = "other" },
		"version":         func(m *ManifestV2) { m.LayoutVersion = 2 },
		"required member": func(m *ManifestV2) { m.Members = m.Members[1:] },
		"path":            func(m *ManifestV2) { m.Members[0].Path = "../escape" },
		"mode":            func(m *ManifestV2) { m.Members[0].Mode = "0600" },
		"digest":          func(m *ManifestV2) { m.Members[0].SHA256 = "bad" },
		"order":           func(m *ManifestV2) { m.Members[0], m.Members[1] = m.Members[1], m.Members[0] },
		"duplicate":       func(m *ManifestV2) { m.Members[1] = m.Members[0] },
		"group":           func(m *ManifestV2) { m.InstalledAssets.RunnerContracts.Members = nil },
		"behavior":        func(m *ManifestV2) { m.InstalledAssets.ManagedFixture.BehaviorIdentity = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			var m ManifestV2
			if err := json.Unmarshal(data, &m); err != nil {
				t.Fatal(err)
			}
			mutate(&m)
			b, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := DecodePinnedManifest(b, manifestPin(b)); err == nil {
				t.Fatal("structurally invalid pinned manifest accepted")
			}
		})
	}
	for _, bad := range [][]byte{
		bytes.Replace(data, []byte(`"layout_version":1`), []byte(`"layout_version":1,"unknown":true`), 1),
		bytes.Replace(data, []byte(`"source_layout_sha256":`), []byte(`"schema":"other","source_layout_sha256":`), 1),
		append(append([]byte{}, data...), []byte("\n{}")...),
		[]byte("null"),
	} {
		if _, err := DecodePinnedManifest(bad, manifestPin(bad)); err == nil {
			t.Fatal("unknown/duplicate/trailing/null structure accepted")
		}
	}
}

func TestOpenPinnedSessionDifferentInventoryAndPhysicalRejections(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	release, binary := releaseBinary(t, repo)
	stageFresh := func(t *testing.T) (string, []byte) {
		t.Helper()
		root := filepath.Join(t.TempDir(), "bundle")
		if _, err := Stage(StageRequest{SourceRoot: repo, LayoutPath: filepath.Join(repo, "config/bundle-layout-v1.json"), BinaryPath: binary, OutputRoot: root, Release: release}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(root, "bundle-manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		return root, data
	}
	stage := func(t *testing.T) (string, []byte) {
		t.Helper()
		root, data := stageFresh(t)
		p := filepath.Join(root, "bundle-manifest.json")
		m, err := DecodeManifest(data)
		if err != nil {
			t.Fatal(err)
		}
		// Controlled stand-in for an already captured, smaller inventory.
		group := m.InstalledAssets.RunnerContracts.Members
		removed := group[len(group)-1]
		m.InstalledAssets.RunnerContracts.Members = group[:len(group)-1]
		for i, member := range m.Members {
			if member.Path == removed {
				m.Members = append(m.Members[:i], m.Members[i+1:]...)
				break
			}
		}
		m.SourceLayoutSHA256 = strings.Repeat("a", 64)
		if err := m.Validate(); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(removed))); err != nil {
			t.Fatal(err)
		}
		data, err = json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0644); err != nil {
			t.Fatal(err)
		}
		return root, data
	}
	for _, mode := range []struct {
		name   string
		stage  func(*testing.T) (string, []byte)
		decode func([]byte, string) (ManifestV2, error)
	}{
		{"fresh", stageFresh, func(data []byte, _ string) (ManifestV2, error) { return DecodeManifest(data) }},
		{"pinned", stage, DecodePinnedManifest},
	} {
		t.Run("single-decode-"+mode.name, func(t *testing.T) {
			r, b := mode.stage(t)
			before := treeSnapshot(t, r)
			calls := 0
			s, err := openSession(r, func(data []byte) (ManifestV2, error) {
				calls++
				return mode.decode(data, manifestPin(b))
			})
			if err != nil {
				t.Fatal(err)
			}
			manifest, err := mode.decode(b, manifestPin(b))
			if err != nil {
				t.Fatal(err)
			}
			want, err := NewSession(r, b, manifest)
			if err != nil || !reflect.DeepEqual(s, want) {
				t.Fatalf("session differs from exact-byte public constructor: err=%v", err)
			}
			if !reflect.DeepEqual(before, treeSnapshot(t, r)) {
				t.Fatal("session opening mutated the bundle")
			}
			if calls != 1 {
				t.Fatalf("fresh verified session decoded manifest %d times; want 1", calls)
			}
		})
		for _, physicalFault := range []bool{false, true} {
			name := "manifest-reread-" + mode.name
			if physicalFault {
				name = "physical-before-reread-" + mode.name
			}
			t.Run(name, func(t *testing.T) {
				r, b := mode.stage(t)
				calls := 0
				var mutated []string
				_, err := openSession(r, func(data []byte) (ManifestV2, error) {
					calls++
					m, err := mode.decode(data, manifestPin(b))
					if err != nil {
						return m, err
					}
					if err := os.WriteFile(filepath.Join(r, "bundle-manifest.json"), append(append([]byte{}, b...), '\n'), 0644); err != nil {
						t.Fatal(err)
					}
					if physicalFault {
						if err := os.Remove(filepath.Join(r, "LICENSE")); err != nil {
							t.Fatal(err)
						}
					}
					mutated = treeSnapshot(t, r)
					return m, nil
				})
				if physicalFault {
					var failure *VerificationError
					want := []Difference{{Class: "missing", Path: "LICENSE"}}
					if !errors.As(err, &failure) || failure.Code != "bundle_member_missing" || failure.Path != "LICENSE" || !reflect.DeepEqual(failure.Differences, want) {
						t.Fatalf("physical verification did not precede manifest reread: err=%v failure=%#v", err, failure)
					}
				} else if err == nil || err.Error() != "bundle manifest changed after verification" {
					t.Fatalf("mandatory fresh manifest reread was bypassed: err=%v", err)
				}
				if calls != 1 || !reflect.DeepEqual(mutated, treeSnapshot(t, r)) {
					t.Fatalf("fault opening decoded %d times or mutated the controlled damaged bundle", calls)
				}
			})
		}
		t.Run("first-decode-before-physical-"+mode.name, func(t *testing.T) {
			r, b := mode.stage(t)
			if err := os.WriteFile(filepath.Join(r, "bundle-manifest.json"), []byte("null"), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(r, "LICENSE")); err != nil {
				t.Fatal(err)
			}
			before := treeSnapshot(t, r)
			calls := 0
			_, err := openSession(r, func(data []byte) (ManifestV2, error) {
				calls++
				return mode.decode(data, manifestPin(b))
			})
			var failure *VerificationError
			if !errors.As(err, &failure) || failure.Code != "bundle_manifest_invalid" || failure.Path != "bundle-manifest.json" || len(failure.Differences) != 0 || calls != 1 {
				t.Fatalf("first decode refusal lost precedence: err=%v failure=%#v calls=%d", err, failure, calls)
			}
			if !reflect.DeepEqual(before, treeSnapshot(t, r)) {
				t.Fatal("first decode refusal mutated the bundle")
			}
		})
		t.Run("fresh-verification-each-open-"+mode.name, func(t *testing.T) {
			r, b := mode.stage(t)
			open := func() (*Session, error) {
				if mode.name == "fresh" {
					return OpenSession(r)
				}
				return OpenPinnedSession(r, manifestPin(b))
			}
			if _, err := open(); err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(r, "LICENSE")
			data, err := os.ReadFile(p)
			if err != nil || len(data) == 0 {
				t.Fatalf("controlled LICENSE unavailable: %v", err)
			}
			data[0] ^= 1
			if err := os.WriteFile(p, data, 0644); err != nil {
				t.Fatal(err)
			}
			before := treeSnapshot(t, r)
			_, err = open()
			var failure *VerificationError
			want := []Difference{{Class: "digest", Path: "LICENSE"}}
			if !errors.As(err, &failure) || failure.Code != "bundle_member_digest_mismatch" || failure.Path != "LICENSE" || !reflect.DeepEqual(failure.Differences, want) {
				t.Fatalf("new open reused prior physical verification: err=%v failure=%#v", err, failure)
			}
			if !reflect.DeepEqual(before, treeSnapshot(t, r)) {
				t.Fatal("second open refusal mutated the bundle")
			}
		})
	}
	root, data := stage(t)
	before := treeSnapshot(t, root)
	if _, err := VerifyRoot(root); err == nil {
		t.Fatal("fresh physical verification accepted a different inventory")
	}
	if _, err := OpenSession(root); err == nil {
		t.Fatal("fresh session accepted a different inventory")
	}
	s, err := OpenPinnedSession(root, manifestPin(data))
	if err != nil || s.ManifestSHA256 != manifestPin(data) || s.SourceLayoutSHA256 != strings.Repeat("a", 64) {
		t.Fatalf("session=%#v err=%v", s, err)
	}
	if !reflect.DeepEqual(before, treeSnapshot(t, root)) {
		t.Fatal("verification mutated the bundle")
	}
	if _, err := s.ReadMember("LICENSE"); err != nil {
		t.Fatal(err)
	}
	for _, pin := range []string{"", strings.Repeat("b", 64)} {
		if _, err := OpenPinnedSession(root, pin); err == nil {
			t.Fatal("missing/foreign pin accepted")
		}
	}
	cases := map[string]struct {
		mutate func(string) error
		class  string
	}{
		"missing": {func(r string) error { return os.Remove(filepath.Join(r, "LICENSE")) }, "missing"},
		"extra":   {func(r string) error { return os.WriteFile(filepath.Join(r, "extra"), []byte("x"), 0644) }, "extra"},
		"type": {func(r string) error {
			p := filepath.Join(r, "LICENSE")
			if err := os.Remove(p); err != nil {
				return err
			}
			return os.Mkdir(p, 0755)
		}, "type"},
		"symlink": {func(r string) error {
			p := filepath.Join(r, "LICENSE")
			if err := os.Remove(p); err != nil {
				return err
			}
			return os.Symlink("COPYRIGHTS", p)
		}, "type"},
		"special": {func(r string) error {
			p := filepath.Join(r, "LICENSE")
			if err := os.Remove(p); err != nil {
				return err
			}
			return syscall.Mkfifo(p, 0644)
		}, "type"},
		"link": {func(r string) error {
			return os.Link(filepath.Join(r, "LICENSE"), filepath.Join(t.TempDir(), "outside"))
		}, "link"},
		"mode":          {func(r string) error { return os.Chmod(filepath.Join(r, "LICENSE"), 0600) }, "mode"},
		"manifest mode": {func(r string) error { return os.Chmod(filepath.Join(r, "bundle-manifest.json"), 0600) }, "mode"},
		"manifest link": {func(r string) error {
			return os.Link(filepath.Join(r, "bundle-manifest.json"), filepath.Join(t.TempDir(), "outside"))
		}, "link"},
		"directory mode": {func(r string) error { return os.Chmod(filepath.Join(r, "share"), 0700) }, "mode"},
		"root mode":      {func(r string) error { return os.Chmod(r, 0700) }, "mode"},
		"size":           {func(r string) error { return os.WriteFile(filepath.Join(r, "LICENSE"), []byte("short"), 0644) }, "size"},
		"digest": {func(r string) error {
			p := filepath.Join(r, "LICENSE")
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			b[0] ^= 1
			return os.WriteFile(p, b, 0644)
		}, "digest"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r, b := stage(t)
			if err := tc.mutate(r); err != nil {
				t.Fatal(err)
			}
			_, err := OpenPinnedSession(r, manifestPin(b))
			var failure *VerificationError
			if !errors.As(err, &failure) || len(failure.Differences) == 0 || failure.Differences[0].Class != tc.class {
				t.Fatalf("failure=%#v err=%v wanted=%s", failure, err, tc.class)
			}
		})
	}
	t.Run("changed manifest even if members unchanged", func(t *testing.T) {
		r, b := stage(t)
		if err := os.WriteFile(filepath.Join(r, "bundle-manifest.json"), append(b, '\n'), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenPinnedSession(r, manifestPin(b)); err == nil {
			t.Fatal("changed manifest bytes accepted")
		}
	})
	t.Run("binary release identity", func(t *testing.T) {
		r, b := stage(t)
		var m ManifestV2
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		m.Release.Version = "v-other"
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(r, "bundle-manifest.json"), b, 0644); err != nil {
			t.Fatal(err)
		}
		_, err = OpenPinnedSession(r, manifestPin(b))
		var failure *VerificationError
		if !errors.As(err, &failure) || failure.Code != "bundle_identity_mismatch" {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("session retains root custody", func(t *testing.T) {
		r, b := stage(t)
		s, err := OpenPinnedSession(r, manifestPin(b))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(r, r+"-moved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(r, 0755); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ReadMember("LICENSE"); err == nil {
			t.Fatal("replaced root accepted")
		}
	})
}
