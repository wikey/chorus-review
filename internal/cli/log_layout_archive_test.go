package cli

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/archive"
)

func TestEarlierV2GenerationInDigestValidV3ArchiveRefusesAtIngress(t *testing.T) {
	root := t.TempDir()
	var out, diagnostic bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &out, &diagnostic); code != 0 {
		t.Fatalf("sing: %d %s", code, diagnostic.String())
	}
	runDir := decodeResult(t, out.Bytes())["run"].(string)
	source, destination := filepath.Join(root, "current.chorus"), filepath.Join(root, "earlier.chorus")
	out.Reset()
	diagnostic.Reset()
	if code := runArchive(context.Background(), []string{runDir, "--output", source}, &out, &diagnostic); code != 0 {
		t.Fatalf("archive: %d %s", code, diagnostic.String())
	}
	rewriteArchiveFirstLayout(t, source, destination)
	if _, err := archive.Open(destination); err == nil {
		t.Fatal("earlier generation exposed archive reader")
	} else {
		var invalid *archive.InvalidError
		if !errors.As(err, &invalid) || invalid.Stage != 4 || !strings.Contains(invalid.Reason, `unsupported layout_generation "chorus-review.layout.run-local.v2"`) {
			t.Fatalf("archive refusal: %v", err)
		}
	}
	out.Reset()
	diagnostic.Reset()
	if code := Run(context.Background(), []string{"listen", destination}, &out, &diagnostic); code == 0 || !strings.Contains(out.String()+diagnostic.String(), `unsupported layout_generation "chorus-review.layout.run-local.v2"`) {
		t.Fatalf("foreign listen: %d %s %s", code, out.String(), diagnostic.String())
	}
}

func rewriteArchiveFirstLayout(t *testing.T, source, destination string) {
	rewriteArchiveFirstLayoutGeneration(t, source, destination, []byte("chorus-review.layout.run-local.v3"), []byte("chorus-review.layout.run-local.v2"))
}

// rewriteArchiveFirstLayoutGeneration rewrites the preserved first log entry
// from one exact layout generation to another, keeping the valid v3 manifest
// digest-consistent.
func rewriteArchiveFirstLayoutGeneration(t *testing.T, source, destination string, from, to []byte) {
	t.Helper()
	input, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	reader := tar.NewReader(input)
	type item struct {
		name string
		data []byte
	}
	var manifest archive.Manifest
	var members []item
	for {
		header, e := reader.Next()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		payload, e := io.ReadAll(reader)
		if e != nil {
			t.Fatal(e)
		}
		if header.Name == "manifest.json" {
			if e = json.Unmarshal(payload, &manifest); e != nil {
				t.Fatal(e)
			}
		} else {
			members = append(members, item{header.Name, payload})
		}
	}
	if len(members) == 0 || members[0].name != manifest.LogMember {
		t.Fatal("archive log member missing")
	}
	changed := syntheticFirstLayout(t, members[0].data, string(from), string(to))
	manifest.PayloadByteLength += int64(len(changed) - len(members[0].data))
	members[0].data = changed
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(changed))
	manifest.SourceLogDigest = digest
	manifest.Members[0].Digest = digest
	manifest.Members[0].ByteLength = int64(len(changed))
	head, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	head = append(head, '\n')
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	writer := tar.NewWriter(output)
	write := func(name string, data []byte) {
		header := &tar.Header{Name: name, Mode: 0600, Uid: 0, Gid: 0, Size: int64(len(data)), ModTime: time.Unix(0, 0).UTC(), Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}
		if e := writer.WriteHeader(header); e != nil {
			t.Fatal(e)
		}
		if _, e := writer.Write(data); e != nil {
			t.Fatal(e)
		}
	}
	write("manifest.json", head)
	for _, member := range members {
		write(member.name, member.data)
	}
	if e := writer.Close(); e != nil {
		t.Fatal(e)
	}
	if e := output.Close(); e != nil {
		t.Fatal(e)
	}
}

// The retained Spec051 case keeps a native-current archive positive and a
// labelled synthetic v1 generation probe with fully corrected v3 digests.
// Generation refusal precedes reduction/reader exposure; archive format stays v3.
func Test051OldArchiveEarlyRefusal(t *testing.T) {
	root := t.TempDir()
	var out, diagnostic bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &out, &diagnostic); code != 0 {
		t.Fatalf("sing: %d %s", code, diagnostic.String())
	}
	runDir := decodeResult(t, out.Bytes())["run"].(string)
	source, destination := filepath.Join(root, "spec051-current.chorus"), filepath.Join(root, "spec051-earlier.chorus")
	out.Reset()
	diagnostic.Reset()
	if code := runArchive(context.Background(), []string{runDir, "--output", source}, &out, &diagnostic); code != 0 {
		t.Fatalf("archive: %d %s", code, diagnostic.String())
	}
	// Native-current positive: this build's run-local.v3 container is admitted.
	if _, err := archive.Open(source); err != nil {
		t.Fatalf("current run-local.v3 archive refused by its own build: %v", err)
	}
	out.Reset()
	diagnostic.Reset()
	if code := Run(context.Background(), []string{"listen", source}, &out, &diagnostic); code != 0 {
		t.Fatalf("current archive listen: %d %s %s", code, out.String(), diagnostic.String())
	}
	rewriteArchiveFirstLayoutGeneration(t, source, destination, []byte("chorus-review.layout.run-local.v3"), []byte("chorus-review.layout.run-local.v1"))
	if _, err := archive.Open(destination); err == nil {
		t.Fatal("old run-local.v1 archive exposed its reader")
	} else {
		var invalid *archive.InvalidError
		if !errors.As(err, &invalid) || invalid.Stage != 4 || !strings.Contains(invalid.Reason, `unsupported layout_generation "chorus-review.layout.run-local.v1"`) {
			t.Fatalf("old-layout archive refusal: %v", err)
		}
	}
	out.Reset()
	diagnostic.Reset()
	if code := Run(context.Background(), []string{"listen", destination}, &out, &diagnostic); code == 0 || !strings.Contains(out.String()+diagnostic.String(), `unsupported layout_generation "chorus-review.layout.run-local.v1"`) {
		t.Fatalf("old-layout archive listen: %d %s %s", code, out.String(), diagnostic.String())
	}
}
