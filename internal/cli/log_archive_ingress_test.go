package cli

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wikey/chorus-review/internal/archive"
	"github.com/wikey/chorus-review/internal/store"
)

func TestV3ArchiveRelocatesAsReadOnlyEvidenceAndRefusesDamagedMember(t *testing.T) {
	root := t.TempDir()
	var out, diagnostic bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &out, &diagnostic); code != 0 {
		t.Fatalf("sing: %d %s", code, diagnostic.String())
	}
	runDir := decodeResult(t, out.Bytes())["run"].(string)
	original := filepath.Join(root, "created.chorus")
	out.Reset()
	diagnostic.Reset()
	if code := runArchive(context.Background(), []string{runDir, "--output", original}, &out, &diagnostic); code != 0 {
		t.Fatalf("archive: %d %s", code, diagnostic.String())
	}
	foreign := t.TempDir()
	moved := filepath.Join(foreign, "relocated.chorus")
	if err := os.Rename(original, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, "storage")); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(moved)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := archive.Open(moved)
	if err != nil {
		t.Fatal(err)
	}
	if admitted.ReportMember() == nil {
		t.Fatal("archive lost its report")
	}
	if _, _, err = listenArchive(moved, "json"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(moved)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("archive read changed immutable bytes: %v", err)
	}
	if files, err := os.ReadDir(foreign); err != nil || len(files) != 1 {
		t.Fatalf("archive reader materialized run: %v %v", files, err)
	}

	// Keep the manifest and header canonical. A one-byte mutation of the v2 log
	// must refuse at the member-identity stage before any report is exposed.
	manifestBytes, err := json.Marshal(admitted.Manifest())
	if err != nil {
		t.Fatal(err)
	}
	manifestLength := len(manifestBytes) + 1
	offset := 512 + (manifestLength+511)/512*512 + 512
	corrupt := append([]byte(nil), before...)
	if offset >= len(corrupt) {
		t.Fatal("archive log member unavailable")
	}
	corrupt[offset] ^= 1
	damaged := filepath.Join(t.TempDir(), "damaged.chorus")
	if err := os.WriteFile(damaged, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := archive.Open(damaged)
	var invalid *archive.InvalidError
	if file != nil || !errors.As(err, &invalid) || invalid.Stage != 3 {
		t.Fatalf("damaged current v3 archive admitted: %v", err)
	}
	if _, _, err = listenArchive(damaged, "json"); err == nil {
		t.Fatal("listen exposed damaged archive")
	}
}

func TestNestedSameV3MembersRefuseAtManifestIngress(t *testing.T) {
	root := t.TempDir()
	var output, diagnostic bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &output, &diagnostic); code != 0 {
		t.Fatalf("sing: %d %s", code, diagnostic.String())
	}
	runDir := decodeResult(t, output.Bytes())["run"].(string)
	source := filepath.Join(root, "flat.chorus")
	output.Reset()
	diagnostic.Reset()
	if code := runArchive(context.Background(), []string{runDir, "--output", source}, &output, &diagnostic); code != 0 {
		t.Fatalf("archive: %d %s", code, diagnostic.String())
	}
	admitted, err := archive.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	manifest := admitted.Manifest()
	base := "runs/" + manifest.SourceRunID + "/"
	manifest.LogMember = base + "run-log.jsonl"
	manifest.Members[0].Path = manifest.LogMember
	if manifest.ReportMember != nil {
		nested := base + "report.md"
		manifest.ReportMember = &nested
		manifest.Members[1].Path = nested
	}
	header, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	header = append(header, '\n')
	input, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	reader := tar.NewReader(input)
	destination := filepath.Join(root, "nested.chorus")
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	writer := tar.NewWriter(out)
	for index := 0; ; index++ {
		member, readErr := reader.Next()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			t.Fatal(readErr)
		}
		data, readErr := io.ReadAll(reader)
		if readErr != nil {
			t.Fatal(readErr)
		}
		name := member.Name
		if index == 0 {
			data = header
		} else {
			name = manifest.Members[index-1].Path
		}
		newHeader := &tar.Header{Name: name, Mode: 0600, Size: int64(len(data)), ModTime: time.Unix(0, 0).UTC(), Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}
		if err = writer.WriteHeader(newHeader); err != nil {
			t.Fatal(err)
		}
		if _, err = writer.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err = out.Close(); err != nil {
		t.Fatal(err)
	}
	if file, err := archive.Open(destination); err == nil || file != nil {
		t.Fatalf("superseded same-v3 member paths admitted: %v", err)
	} else {
		var invalid *archive.InvalidError
		if !errors.As(err, &invalid) || invalid.Stage != 2 {
			t.Fatalf("wrong nested-layout refusal: %v", err)
		}
	}
}

func TestV3ArchiveWriterDoesNotReopenSelectedRunContentAfterRead(t *testing.T) {
	root := t.TempDir()
	var out, diagnostic bytes.Buffer
	if code := Run(context.Background(), append([]string{"sing"}, fixtureArgs(t, root, "review")...), &out, &diagnostic); code != 0 {
		t.Fatalf("sing: %d %s", code, diagnostic.String())
	}
	runDir := decodeResult(t, out.Bytes())["run"].(string)
	reader, _, err := store.OpenReader(runDir)
	if err != nil {
		t.Fatal(err)
	}
	shards, err := os.ReadDir(filepath.Join(runDir, "blobs", "sha256"))
	if err != nil || len(shards) == 0 {
		t.Fatalf("run has no content: %v", err)
	}
	var first string
	for _, shard := range shards {
		names, e := os.ReadDir(filepath.Join(runDir, "blobs", "sha256", shard.Name()))
		if e != nil {
			t.Fatal(e)
		}
		if len(names) > 0 {
			first = "sha256:" + shard.Name() + names[0].Name()
			break
		}
	}
	if first == "" {
		t.Fatal("run has no blob member")
	}
	path, err := reader.BlobPath(store.ContentRef{BlobRef: first, ByteLength: 0})
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	destination := filepath.Join(root, "captured.chorus")
	writer := archive.Writer{Fault: func(point string) error {
		if point == "member" {
			count++
			if count == 4 {
				if e := os.Rename(path, path+".moved"); e != nil {
					return e
				}
			}
		}
		return nil
	}}
	result, err := writer.Create(context.Background(), runDir, destination)
	if err != nil || result.ArchiveDigest == "" {
		t.Fatalf("archive re-read run source after opening its member: %v (%+v)", err, result)
	}
	if count < 4 {
		t.Fatalf("archive did not stream any blob: %d", count)
	}
	if _, err = archive.Open(destination); err != nil {
		t.Fatalf("written archive does not retain removed live content: %v", err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("test did not move selected run content")
	}
	if _, err = os.Stat(path + ".moved"); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(result.Source, filepath.Join(root, "storage")+".pre-run-inputs") {
		t.Fatal("archive selected pre-run blob source")
	}
}
