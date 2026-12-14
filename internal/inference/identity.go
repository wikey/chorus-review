package inference

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// FileIdentity is bounded file evidence for the observed executable.
type FileIdentity struct {
	Kind          string `json:"kind"`
	Mode          string `json:"mode"`
	Size          int64  `json:"size"`
	MTimeUnixNano int64  `json:"mtime_unix_nano"`
	Device        uint64 `json:"device"`
	Inode         uint64 `json:"inode"`
}

// ObservedIdentity is per-attempt verified identity evidence. It is never an
// equality gate: an identity change between attempts is evidence, not failure.
// The client's version self-description is host-declared corroboration and
// lives with the host-declared facts, not here.
type ObservedIdentity struct {
	RegisteredPath   string       `json:"registered_path"`
	Realpath         string       `json:"realpath"`
	ExecutableSHA256 string       `json:"executable_sha256"`
	FileIdentity     FileIdentity `json:"file_identity"`
}

// FixtureIdentity is the explicit in_process_fixture identity: executable
// gates and file evidence are not applicable.
func FixtureIdentity() ObservedIdentity {
	return ObservedIdentity{FileIdentity: FileIdentity{Kind: "fixture"}}
}

// ObserveIdentity records the executable identity at launch.
func ObserveIdentity(registeredPath string) (ObservedIdentity, error) {
	real, err := filepath.EvalSymlinks(registeredPath)
	if err != nil {
		return ObservedIdentity{}, err
	}
	info, err := os.Stat(real)
	if err != nil {
		return ObservedIdentity{}, err
	}
	digest, err := fileDigest(real)
	if err != nil {
		return ObservedIdentity{}, err
	}
	identity := FileIdentity{
		Kind:          "regular",
		Mode:          fmt.Sprintf("%04o", info.Mode().Perm()),
		Size:          info.Size(),
		MTimeUnixNano: info.ModTime().UnixNano(),
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		identity.Device = uint64(stat.Dev)
		identity.Inode = stat.Ino
	}
	return ObservedIdentity{RegisteredPath: registeredPath, Realpath: real, ExecutableSHA256: digest, FileIdentity: identity}, nil
}

func fileDigest(name string) (string, error) {
	file, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, file); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}
