package buildinfo

import (
	"runtime"
	"testing"
)

func TestIdentityRenderParseAndReleaseValidation(t *testing.T) {
	id := Identity{Version: "v1.2.3", Commit: "0123456789abcdef0123456789abcdef01234567", OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}
	if err := id.ValidateRelease(); err != nil {
		t.Fatal(err)
	}
	got, err := Parse(id.Render())
	if err != nil || got != id {
		t.Fatalf("got=%#v err=%v", got, err)
	}
	for _, bad := range []Identity{{Version: "development", Commit: id.Commit, OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}, {Version: id.Version, Commit: "unknown", OperatingSystem: runtime.GOOS, Architecture: runtime.GOARCH}, {Version: id.Version, Commit: id.Commit, OperatingSystem: "", Architecture: runtime.GOARCH}} {
		if bad.ValidateRelease() == nil {
			t.Fatalf("release identity accepted: %#v", bad)
		}
	}
}

func TestCurrentIsCandid(t *testing.T) {
	id := Current()
	if id.OperatingSystem != runtime.GOOS || id.Architecture != runtime.GOARCH || id.Render() == "" {
		t.Fatalf("unexpected current identity: %#v", id)
	}
	if id.Commit == "unknown" && !id.Development {
		t.Fatal("unknown commit presented as release")
	}
}
