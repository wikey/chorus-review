package bundle

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/wikey/chorus-review/internal/buildinfo"
)

const VerificationSchemaV1 = "chorus-review.bundle-verification.v1"

type VerificationResult struct {
	SchemaVersion   string `json:"schema_version"`
	Outcome         string `json:"outcome"`
	BundleRoot      string `json:"bundle_root"`
	Manifest        string `json:"manifest"`
	Version         string `json:"version"`
	Commit          string `json:"commit"`
	OperatingSystem string `json:"operating_system"`
	Architecture    string `json:"architecture"`
	MemberCount     int    `json:"member_count"`
	TotalBytes      int64  `json:"total_bytes"`
	ManifestSHA256  string `json:"manifest_sha256"`
}
type VerificationError struct {
	Code, Path  string
	Differences []Difference
}

func (e *VerificationError) Error() string {
	if e.Path != "" {
		return e.Code + ": " + e.Path
	}
	return e.Code
}
func verifyError(code, path string, differences []Difference) error {
	return &VerificationError{Code: code, Path: path, Differences: differences}
}
func DiscoverBundleRoot(executable string) (string, string, error) {
	absolute, e := filepath.Abs(executable)
	if e != nil {
		return "", "", e
	}
	physical, e := filepath.EvalSymlinks(absolute)
	if e != nil {
		return "", "", fmt.Errorf("bundle_root_discovery_failed: %s", filepath.Clean(absolute))
	}
	physical = filepath.Clean(physical)
	if filepath.Base(filepath.Dir(physical)) != "bin" {
		return "", physical, fmt.Errorf("bundle_root_discovery_failed: %s", physical)
	}
	return filepath.Dir(filepath.Dir(physical)), physical, nil
}
func VerifyRoot(root string) (VerificationResult, error) {
	return verifyRoot(root, DecodeManifest)
}

func verifyRoot(root string, decode func([]byte) (ManifestV2, error)) (VerificationResult, error) {
	var result VerificationResult
	if !cleanAbsolute(root) {
		return result, verifyError("bundle_root_invalid", root, nil)
	}
	rootInfo, e := os.Lstat(root)
	if e != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return result, verifyError("bundle_root_invalid", root, nil)
	}
	manifestPath := filepath.Join(root, "bundle-manifest.json")
	manifestBytes, manifestInfo, e := readObserved(manifestPath)
	if errors.Is(e, os.ErrNotExist) {
		return result, verifyError("bundle_manifest_missing", "bundle-manifest.json", nil)
	}
	if e != nil || !manifestInfo.Mode().IsRegular() {
		return result, verifyError("bundle_manifest_invalid", "bundle-manifest.json", nil)
	}
	manifest, e := decode(manifestBytes)
	if e != nil {
		return result, verifyError("bundle_manifest_invalid", "bundle-manifest.json", nil)
	}
	tree, e := ExpectedTree(manifest)
	if e != nil {
		return result, verifyError("bundle_manifest_invalid", "bundle-manifest.json", nil)
	}
	actual := map[string]os.FileInfo{}
	e = filepath.WalkDir(root, func(p string, _ os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		rel, _ := filepath.Rel(root, p)
		if rel == "." {
			rel = ""
		}
		info, e := os.Lstat(p)
		if e == nil {
			actual[filepath.ToSlash(rel)] = info
		}
		return e
	})
	if e != nil {
		return result, verifyError("bundle_custody_mismatch", "", nil)
	}
	differences := []Difference{}
	memberData := map[string][]byte{}
	for name, node := range tree {
		info, ok := actual[name]
		if !ok {
			differences = append(differences, Difference{Class: "missing", Path: name})
			continue
		}
		if node.Kind == "directory" {
			if !info.IsDir() {
				differences = append(differences, Difference{Class: "type", Path: name})
			} else if info.Mode().Perm() != 0755 || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
				differences = append(differences, Difference{Class: "mode", Path: name})
			}
			continue
		}
		if !info.Mode().IsRegular() {
			differences = append(differences, Difference{Class: "type", Path: name})
			continue
		}
		data, opened, e := readObserved(filepath.Join(root, filepath.FromSlash(name)))
		if e != nil || !opened.Mode().IsRegular() {
			differences = append(differences, Difference{Class: "type", Path: name})
			continue
		}
		native, ok := opened.Sys().(*syscall.Stat_t)
		if !ok || native.Nlink != 1 {
			differences = append(differences, Difference{Class: "link", Path: name})
		}
		wantMode := os.FileMode(0644)
		if node.Member != nil && node.Member.Mode == "0755" {
			wantMode = 0755
		}
		if opened.Mode().Perm() != wantMode || opened.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
			differences = append(differences, Difference{Class: "mode", Path: name})
		}
		if node.Member != nil {
			if opened.Size() != node.Member.ByteLength {
				differences = append(differences, Difference{Class: "size", Path: name})
			}
			sum := sha256.Sum256(data)
			if fmt.Sprintf("%x", sum) != node.Member.SHA256 {
				differences = append(differences, Difference{Class: "digest", Path: name})
			}
			memberData[name] = data
		}
	}
	for name := range actual {
		if _, ok := tree[name]; !ok {
			differences = append(differences, Difference{Class: "extra", Path: name})
		}
	}
	if len(differences) > 0 {
		SortDifferences(differences)
		first := differences[0]
		return result, verifyError(differenceCode[first.Class], first.Path, differences)
	}
	if e = buildinfo.InspectBytes(memberData["bin/chorus-review"], manifest.Release); e != nil {
		return result, verifyError("bundle_identity_mismatch", "bin/chorus-review", nil)
	}
	sum := sha256.Sum256(manifestBytes)
	var total int64
	for _, member := range manifest.Members {
		total += member.ByteLength
	}
	return VerificationResult{SchemaVersion: VerificationSchemaV1, Outcome: "verified", BundleRoot: root, Manifest: manifestPath, Version: manifest.Release.Version, Commit: manifest.Release.Commit, OperatingSystem: manifest.Release.OperatingSystem, Architecture: manifest.Release.Architecture, MemberCount: len(manifest.Members), TotalBytes: total, ManifestSHA256: fmt.Sprintf("%x", sum)}, nil
}
func readObserved(path string) ([]byte, os.FileInfo, error) {
	fd, e := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, nil, e
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	info, e := file.Stat()
	if e != nil {
		return nil, nil, e
	}
	data, e := io.ReadAll(file)
	return data, info, e
}

var differenceCode = map[string]string{"missing": "bundle_member_missing", "extra": "bundle_member_extra", "type": "bundle_member_type_mismatch", "link": "bundle_member_link_mismatch", "mode": "bundle_member_mode_mismatch", "size": "bundle_member_size_mismatch", "digest": "bundle_member_digest_mismatch"}
