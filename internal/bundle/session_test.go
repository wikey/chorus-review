package bundle

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionDigestGatedRead(t *testing.T) {
	root := t.TempDir()
	m := validManifest()
	memberIndex := 4
	path := filepath.Join(root, filepath.FromSlash(m.Members[memberIndex].Path))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	data := []byte("focuses")
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	m.Members[memberIndex].ByteLength, m.Members[memberIndex].SHA256 = int64(len(data)), fmt.Sprintf("%x", sum)
	s, err := NewSession(root, []byte("manifest"), m)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.ReadMember(m.Members[memberIndex].Path)
	if err != nil || string(got) != string(data) {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("elsewhere", path); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadMember(m.Members[4].Path); err == nil {
		t.Fatal("symlink accepted")
	}
}

func TestSessionRejectsHardLinkAndMutation(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "LICENSE"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(root, "LICENSE"), filepath.Join(root, "COPYRIGHTS")); err != nil {
		t.Fatal(err)
	}
	m := validManifest()
	m.Members[1].SHA256 = "2d711642b726b04401627ca9fbac32f5da7e5c8530fb1903cc4db02258717921"
	s, err := NewSession(root, []byte("manifest"), m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadMember("LICENSE"); err == nil {
		t.Fatal("hard link accepted")
	}
}

func TestUserConfigurationSeedBindingIsExactAndCopied(t *testing.T) {
	var _ func(*Session) UserConfigurationSeedBinding = (*Session).UserConfigurationSeedBinding

	root := t.TempDir()
	manifest := validManifest()
	session, err := NewSession(root, []byte("manifest-v2"), manifest)
	if err != nil {
		t.Fatal(err)
	}
	first := session.UserConfigurationSeedBinding()
	seedPath := manifest.InstalledAssets.UserConfigurationSeed.Members[0]
	seedMember, ok := session.Member(seedPath)
	if !ok || first.ManifestSHA256 != session.ManifestSHA256 || len(first.Members) != len(manifest.InstalledAssets.UserConfigurationSeed.Members) || first.Members[0] != seedMember {
		t.Fatalf("binding=%#v seed=%#v", first, seedMember)
	}

	first.Members[0].Path = "changed"
	first.Members = append(first.Members, Member{})
	session.Manifest.InstalledAssets.UserConfigurationSeed.Members[0] = "changed"
	second := session.UserConfigurationSeedBinding()
	if len(second.Members) != len(manifest.InstalledAssets.UserConfigurationSeed.Members) || second.Members[0] != seedMember {
		t.Fatalf("binding aliases exported values: %#v", second)
	}
}
