package buildinfo

import (
	"bytes"
	binaryinfo "debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
)

var version = "development"
var commit = "unknown"

type Identity struct {
	Version         string `json:"version"`
	Commit          string `json:"commit"`
	OperatingSystem string `json:"operating_system"`
	Architecture    string `json:"architecture"`
	Development     bool   `json:"development"`
	Modified        bool   `json:"modified,omitempty"`
}

func Current() Identity {
	id := Identity{Version: version, Commit: commit, OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	if info, ok := debug.ReadBuildInfo(); ok {
		if id.Version == "development" && info.Main.Version != "" && info.Main.Version != "(devel)" {
			id.Version = info.Main.Version
		}
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				if id.Commit == "unknown" {
					id.Commit = setting.Value
				}
			case "vcs.modified":
				id.Modified = setting.Value == "true"
			}
		}
	}
	id.Development = id.Version == "development" || id.Commit == "unknown" || id.Modified
	return id
}

var releaseCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

func (id Identity) ValidateRelease() error {
	if id.Version == "" || id.Version == "development" || id.Development || id.Modified || !releaseCommit.MatchString(id.Commit) || id.OperatingSystem == "" || id.Architecture == "" {
		return errors.New("build identity is not release-qualified")
	}
	return nil
}

func (id Identity) Render() string {
	return fmt.Sprintf("chorus-review %s commit=%s os=%s arch=%s", id.Version, id.Commit, id.OperatingSystem, id.Architecture)
}

func InspectBinary(path string, want Identity) error {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		return errors.New("release binary is not regular")
	}
	native, ok := stat.Sys().(*syscall.Stat_t)
	if !ok || native.Nlink != 1 {
		return errors.New("release binary link count is not one")
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	return InspectBytes(data, want)
}
func InspectBytes(data []byte, want Identity) error {
	if err := want.ValidateRelease(); err != nil {
		return err
	}
	info, err := binaryinfo.Read(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("release binary build info: %w", err)
	}
	settings := map[string]string{}
	for _, v := range info.Settings {
		settings[v.Key] = v.Value
	}
	if settings["vcs.modified"] == "true" || settings["GOOS"] != want.OperatingSystem || settings["GOARCH"] != want.Architecture || !bytes.Contains(data, []byte(want.Version)) || !bytes.Contains(data, []byte(want.Commit)) {
		return errors.New("release binary identity mismatch")
	}
	return nil
}

func Parse(line string) (Identity, error) {
	fields := strings.Fields(line)
	if len(fields) != 5 || fields[0] != "chorus-review" || !strings.HasPrefix(fields[2], "commit=") || !strings.HasPrefix(fields[3], "os=") || !strings.HasPrefix(fields[4], "arch=") {
		return Identity{}, errors.New("invalid chorus-review build identity")
	}
	id := Identity{Version: fields[1], Commit: strings.TrimPrefix(fields[2], "commit="), OperatingSystem: strings.TrimPrefix(fields[3], "os="), Architecture: strings.TrimPrefix(fields[4], "arch=")}
	id.Development = id.Version == "development" || id.Commit == "unknown"
	return id, nil
}
