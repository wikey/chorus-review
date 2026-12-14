package bundle

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

type NativeRootIdentity struct {
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
}
type Session struct {
	PhysicalRoot       string
	RootIdentity       NativeRootIdentity
	ManifestSHA256     string
	ManifestBytes      []byte
	SourceLayoutSHA256 string
	Manifest           ManifestV2
	members            map[string]Member
	seedMembers        []Member
}

func OpenSession(root string) (*Session, error) {
	return openSession(root, DecodeManifest)
}

// OpenPinnedSession verifies the physical bundle against an already admitted
// manifest pin. It retains all member and binary checks, while the caller owns
// checking the captured root identity and binding against the returned session.
func OpenPinnedSession(root, expectedSHA256 string) (*Session, error) {
	return openSession(root, func(data []byte) (ManifestV2, error) {
		return DecodePinnedManifest(data, expectedSHA256)
	})
}

func openSession(root string, decode func([]byte) (ManifestV2, error)) (*Session, error) {
	var manifest ManifestV2
	verified, err := verifyRoot(root, func(data []byte) (ManifestV2, error) {
		value, err := decode(data)
		if err == nil {
			manifest = value
		}
		return value, err
	})
	if err != nil {
		return nil, err
	}
	data, _, err := readObserved(filepath.Join(root, "bundle-manifest.json"))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if fmt.Sprintf("%x", sum) != verified.ManifestSHA256 {
		return nil, errors.New("bundle manifest changed after verification")
	}
	return NewSession(root, data, manifest)
}

func NewSession(root string, manifestBytes []byte, manifest ManifestV2) (*Session, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || manifest.Validate() != nil {
		return nil, errors.New("invalid verified bundle session")
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("invalid bundle root")
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, errors.New("native root identity unavailable")
	}
	sum := sha256.Sum256(manifestBytes)
	members := make(map[string]Member, len(manifest.Members))
	for _, m := range manifest.Members {
		members[m.Path] = m
	}
	seedMembers := make([]Member, len(manifest.InstalledAssets.UserConfigurationSeed.Members))
	for index, name := range manifest.InstalledAssets.UserConfigurationSeed.Members {
		seedMembers[index] = members[name]
	}
	return &Session{PhysicalRoot: root, RootIdentity: NativeRootIdentity{Device: uint64(st.Dev), Inode: st.Ino}, ManifestSHA256: fmt.Sprintf("%x", sum), ManifestBytes: append([]byte{}, manifestBytes...), SourceLayoutSHA256: manifest.SourceLayoutSHA256, Manifest: manifest, members: members, seedMembers: seedMembers}, nil
}

type UserConfigurationSeedBinding struct {
	ManifestSHA256 string
	Members        []Member
}

func (s *Session) UserConfigurationSeedBinding() UserConfigurationSeedBinding {
	return UserConfigurationSeedBinding{ManifestSHA256: s.ManifestSHA256, Members: append([]Member{}, s.seedMembers...)}
}

func (s *Session) Member(name string) (Member, bool) {
	member, ok := s.members[name]
	return member, ok
}

func (s *Session) ReadMember(name string) ([]byte, error) {
	member, ok := s.members[name]
	if !ok || CanonicalPath(name) != nil {
		return nil, errors.New("bundle member is not selected")
	}
	root, err := os.Lstat(s.PhysicalRoot)
	if err != nil || !root.IsDir() || root.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("bundle root custody mismatch")
	}
	rst, ok := root.Sys().(*syscall.Stat_t)
	if !ok || uint64(rst.Dev) != s.RootIdentity.Device || rst.Ino != s.RootIdentity.Inode {
		return nil, errors.New("bundle root custody mismatch")
	}
	current := s.PhysicalRoot
	if parent := path.Dir(name); parent != "." {
		for _, part := range strings.Split(parent, "/") {
			current = filepath.Join(current, part)
			info, err := os.Lstat(current)
			if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0755 || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
				return nil, errors.New("bundle member ancestor mismatch")
			}
		}
	}
	p := filepath.Join(s.PhysicalRoot, filepath.FromSlash(name))
	fd, err := syscall.Open(p, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), p)
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("bundle member type mismatch")
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Nlink != 1 {
		return nil, errors.New("bundle member link mismatch")
	}
	mode, _ := strconv.ParseUint(member.Mode, 8, 32)
	if info.Mode().Perm() != os.FileMode(mode) || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return nil, errors.New("bundle member mode mismatch")
	}
	if info.Size() != member.ByteLength {
		return nil, errors.New("bundle member size mismatch")
	}
	data, err := io.ReadAll(io.LimitReader(file, member.ByteLength+1))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if fmt.Sprintf("%x", sum) != member.SHA256 {
		return nil, errors.New("bundle member digest mismatch")
	}
	return data, nil
}
