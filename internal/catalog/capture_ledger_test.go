package catalog

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

type captureTestInfo struct {
	mode os.FileMode
	size int64
}

func (i captureTestInfo) Name() string       { return "capture" }
func (i captureTestInfo) Size() int64        { return i.size }
func (i captureTestInfo) Mode() os.FileMode  { return i.mode }
func (i captureTestInfo) ModTime() time.Time { return time.Time{} }
func (i captureTestInfo) IsDir() bool        { return i.mode.IsDir() }
func (i captureTestInfo) Sys() any           { return nil }

type captureTestFile struct {
	io.Reader
	info    os.FileInfo
	statErr error
}

func (f *captureTestFile) Stat() (os.FileInfo, error) { return f.info, f.statErr }
func (f *captureTestFile) Close() error               { return nil }

type failingCaptureReader struct{ err error }

func (r failingCaptureReader) Read([]byte) (int, error) { return 0, r.err }

type shortCaptureReader struct {
	data   []byte
	offset int
}

var captureTestKinds = []captureKind{
	captureRootConfiguration,
	captureProfileCatalog,
	captureFocusCatalog,
	capturePromptCatalog,
	capturePrompt,
	captureTargetCatalog,
	captureReviewBundle,
	capturePresentedSource,
}

func (r *shortCaptureReader) Read(buffer []byte) (int, error) {
	if r.offset == len(r.data) {
		return 0, io.EOF
	}
	count := len(r.data) - r.offset
	if count > 3 {
		count = 3
	}
	copy(buffer, r.data[r.offset:r.offset+count])
	r.offset += count
	return count, nil
}

func TestCaptureLedgerAppliesExactPerConsumerLimits(t *testing.T) {
	for _, kind := range captureTestKinds {
		t.Run(string(kind), func(t *testing.T) {
			limit := captureCeiling(kind)
			if limit <= 0 {
				t.Fatalf("limit = %d", limit)
			}
			for _, delta := range []int64{0, 1} {
				data := bytes.Repeat([]byte{'x'}, int(limit+delta))
				opens := 0
				ledger := newCaptureLedger(func(string) (captureFile, error) {
					opens++
					return &captureTestFile{Reader: bytes.NewReader(data), info: captureTestInfo{mode: 0o600}}, nil
				})
				got, _, err := ledger.capture("/inputs/value", "", kind)
				if delta == 0 && (err != nil || int64(len(got)) != limit) {
					t.Fatalf("exact maximum: len=%d err=%v", len(got), err)
				}
				if delta == 1 && (err == nil || !errors.Is(err, ErrConfigurationInputOversized)) {
					t.Fatalf("maximum plus one: err=%v", err)
				}
				if opens != 1 {
					t.Fatalf("opens = %d", opens)
				}
			}
		})
	}
}

func TestCaptureLedgerReusesBytesAndTerminalFailuresWithoutReopen(t *testing.T) {
	data := bytes.Repeat([]byte{'p'}, MaxPresentedSourceBytes+1)
	opens := 0
	ledger := newCaptureLedger(func(string) (captureFile, error) {
		opens++
		return &captureTestFile{Reader: bytes.NewReader(data), info: captureTestInfo{mode: 0o600}}, nil
	})
	first, firstRef, err := ledger.capture("/inputs/shared", "", capturePrompt)
	if err != nil || !bytes.Equal(first, data) {
		t.Fatalf("larger consumer capture: len=%d err=%v", len(first), err)
	}
	first[0] = 'x'
	if _, _, err = ledger.capture("/inputs/shared", "", capturePresentedSource); err == nil || !errors.Is(err, ErrConfigurationInputOversized) {
		t.Fatalf("smaller consumer reused oversized bytes: %v", err)
	}
	again, againRef, err := ledger.capture("/inputs/shared", "", capturePrompt)
	if err != nil || again[0] != 'p' || againRef != firstRef || opens != 1 {
		t.Fatalf("cached bytes were reopened or aliased: first=%#v again=%#v opens=%d err=%v", firstRef, againRef, opens, err)
	}

	wantErr := errors.New("injected read failure")
	opens = 0
	failed := newCaptureLedger(func(string) (captureFile, error) {
		opens++
		return &captureTestFile{Reader: failingCaptureReader{err: wantErr}, info: captureTestInfo{mode: 0o600}}, nil
	})
	for _, kind := range []captureKind{capturePresentedSource, capturePrompt} {
		if _, _, err = failed.capture("/inputs/failed", "", kind); !errors.Is(err, wantErr) {
			t.Fatalf("terminal failure = %v", err)
		}
	}
	if opens != 1 {
		t.Fatalf("terminal failure reopened path %d times", opens)
	}
}

func TestCaptureLedgerReadsOpenedDescriptorToEOFAndObservedCeiling(t *testing.T) {
	for _, kind := range captureTestKinds {
		t.Run(string(kind), func(t *testing.T) {
			want := []byte("many short successful reads")
			ledger := newCaptureLedger(func(string) (captureFile, error) {
				return &captureTestFile{Reader: &shortCaptureReader{data: want}, info: captureTestInfo{mode: 0o600, size: int64(len(want))}}, nil
			})
			got, _, err := ledger.capture("/inputs/short", "", kind)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("short-read capture=%q err=%v", got, err)
			}

			wantErr := errors.New("injected read failure")
			ledger = newCaptureLedger(func(string) (captureFile, error) {
				return &captureTestFile{Reader: failingCaptureReader{err: wantErr}, info: captureTestInfo{mode: 0o600}}, nil
			})
			if _, _, err = ledger.capture("/inputs/read-failure", "", kind); !errors.Is(err, wantErr) {
				t.Fatalf("injected read failure=%v", err)
			}

			limit := captureCeiling(kind)
			grown := bytes.Repeat([]byte{'g'}, int(limit+1))
			ledger = newCaptureLedger(func(string) (captureFile, error) {
				return &captureTestFile{Reader: bytes.NewReader(grown), info: captureTestInfo{mode: 0o600, size: limit}}, nil
			})
			if _, _, err = ledger.capture("/inputs/grown", "", kind); err == nil || !errors.Is(err, ErrConfigurationInputOversized) {
				t.Fatalf("descriptor growth past observed maximum was accepted: %v", err)
			}
		})
	}
}

func TestCaptureLedgerKeepsOpenedDescriptorAcrossPathReplacement(t *testing.T) {
	for _, kind := range captureTestKinds {
		t.Run(string(kind), func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "input")
			replacement := filepath.Join(root, "replacement")
			if err := os.WriteFile(path, []byte("opened bytes"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(replacement, []byte("replacement bytes"), 0o600); err != nil {
				t.Fatal(err)
			}
			opens := 0
			ledger := newCaptureLedger(func(name string) (captureFile, error) {
				opens++
				file, err := os.Open(name)
				if err != nil {
					return nil, err
				}
				if err = os.Rename(replacement, name); err != nil {
					file.Close()
					return nil, err
				}
				return file, nil
			})
			got, _, err := ledger.capture(path, root, kind)
			current, readErr := os.ReadFile(path)
			if err != nil || readErr != nil || string(got) != "opened bytes" || string(current) != "replacement bytes" || opens != 1 {
				t.Fatalf("captured=%q current=%q opens=%d err=%v read=%v", got, current, opens, err, readErr)
			}
		})
	}
}

func TestCaptureLedgerRejectsOpenedNonRegularDescriptorModesForEveryKind(t *testing.T) {
	for _, kind := range captureTestKinds {
		t.Run(string(kind), func(t *testing.T) {
			for _, descriptor := range []struct {
				name string
				mode os.FileMode
			}{
				{"directory", os.ModeDir},
				{"fifo", os.ModeNamedPipe},
				{"socket", os.ModeSocket},
				{"device", os.ModeDevice},
			} {
				t.Run(descriptor.name, func(t *testing.T) {
					ledger := newCaptureLedger(func(string) (captureFile, error) {
						return &captureTestFile{Reader: bytes.NewReader(nil), info: captureTestInfo{mode: descriptor.mode | 0o600}}, nil
					})
					if _, _, err := ledger.capture("/inputs/"+descriptor.name, "", kind); err == nil || !errors.Is(err, ErrConfigurationInputNonRegular) {
						t.Fatalf("opened %s-mode descriptor accepted: %v", descriptor.name, err)
					}
				})
			}
		})
	}
}

func TestCaptureLedgerUsesLexicalKeysAndOpenedDescriptorType(t *testing.T) {
	root := t.TempDir()
	regular := filepath.Join(t.TempDir(), "regular")
	if err := os.WriteFile(regular, []byte("regular bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlink := filepath.Join(root, "linked")
	if err := os.Symlink(regular, symlink); err != nil {
		t.Fatal(err)
	}
	for _, kind := range captureTestKinds {
		ledger := newCaptureLedger(defaultCaptureOpen)
		got, _, err := ledger.capture(symlink, root, kind)
		if err != nil || string(got) != "regular bytes" {
			t.Fatalf("%s symlink-to-regular capture = %q, %v", kind, got, err)
		}
	}
	ledger := newCaptureLedger(defaultCaptureOpen)
	var err error
	if _, _, err = ledger.capture(filepath.Join(root, "..", "escape"), root, capturePrompt); err == nil || !errors.Is(err, ErrConfigurationPathRejected) {
		t.Fatalf("lexical escape accepted: %v", err)
	}
	if _, _, err = ledger.capture(root, "", capturePrompt); err == nil || !errors.Is(err, ErrConfigurationInputNonRegular) {
		t.Fatalf("directory accepted: %v", err)
	}

	fifo := filepath.Join(t.TempDir(), "fifo")
	if err = syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	if _, _, err = ledger.capture(fifo, "", capturePrompt); err == nil || !errors.Is(err, ErrConfigurationInputNonRegular) {
		t.Fatalf("FIFO accepted or blocked: %v", err)
	}

	socket := filepath.Join(t.TempDir(), "socket")
	listener, listenErr := net.Listen("unix", socket)
	if listenErr == nil {
		defer listener.Close()
		if _, _, err = ledger.capture(socket, "", capturePrompt); err == nil {
			t.Fatal("Unix socket accepted")
		}
	}
	if _, statErr := os.Stat("/dev/null"); statErr == nil {
		if _, _, err = ledger.capture("/dev/null", "", capturePrompt); err == nil || !errors.Is(err, ErrConfigurationInputNonRegular) {
			t.Fatalf("device accepted: %v", err)
		}
	}
}

func TestResolveConfigurationPathIsLexicallyConfined(t *testing.T) {
	root := "/home/user/.config/chorus-review"
	got, err := resolveConfigurationPath(root, "prompts/review.md")
	if err != nil || got != "/home/user/.config/chorus-review/prompts/review.md" {
		t.Fatalf("resolved path = %q, %v", got, err)
	}
	for _, value := range []string{"", ".", "../review.md", "prompts/../review.md", "/review.md", `prompts\\review.md`} {
		if _, err := resolveConfigurationPath(root, value); err == nil {
			t.Fatalf("invalid path %q accepted", value)
		}
	}
	if _, err := resolveConfigurationPath("relative", "review.md"); err == nil || !strings.Contains(err.Error(), "configuration root") {
		t.Fatalf("relative root accepted: %v", err)
	}
}
