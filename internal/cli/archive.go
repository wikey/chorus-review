package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/wikey/chorus-review/internal/archive"
	runpkg "github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
)

// ArchiveResult is the log-anchored archive-command-result-v2 stdout line.
type ArchiveResult struct {
	SchemaVersion      string  `json:"schema_version"`
	Command            string  `json:"command"`
	Outcome            string  `json:"outcome"`
	Source             string  `json:"source"`
	SourceRunID        *string `json:"source_run_id"`
	Archive            *string `json:"archive"`
	ArchiveDigest      *string `json:"archive_content_digest"`
	ByteLength         *int64  `json:"byte_length"`
	PayloadMemberCount *int    `json:"payload_member_count"`
	FailureCode        *string `json:"failure_code"`
}

func runArchive(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		fmt.Fprintln(stderr, "archive requires one live run path before its flags")
		return 2
	}
	source, rest := args[0], args[1:]
	if hasSingleDashFlag(rest, "output") {
		fmt.Fprintln(stderr, "archive requires --output")
		return 2
	}
	flags := flag.NewFlagSet("archive", flag.ContinueOnError)
	flags.SetOutput(stderr)
	setFlagUsage(flags, stderr, "Usage: chorus-review archive RUN --output FILE.chorus")
	var output exactStringFlag
	flags.Var(&output, "output", "destination .chorus file")
	if err := flags.Parse(rest); err != nil || flags.NArg() != 0 || output.count != 1 || output.value == "" || !strings.HasSuffix(output.value, ".chorus") {
		if err == nil {
			fmt.Fprintln(stderr, "archive requires --output <file.chorus> and no extra positional arguments")
		}
		return 2
	}
	if ctx.Err() != nil {
		fmt.Fprintln(stderr, "interrupted")
		return 130
	}
	fmt.Fprintln(stderr, "archiving live run")
	created, err := archive.Create(ctx, source, output.value)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			fmt.Fprintln(stderr, "interrupted")
			return 130
		}
		code := "archive_publication_failed"
		var creation *archive.CreateError
		if errors.As(err, &creation) {
			code = creation.Code
		}
		result := archiveResult(created, "failed")
		result.FailureCode = strPtr(code)
		fmt.Fprintf(stderr, "archive: %v\n", err)
		_ = writeArchiveResult(stdout, result)
		return 1
	}
	fmt.Fprintln(stderr, "WARNING: archive contains exact, unredacted source, model, operator, and evidence bytes; review it before sharing.")
	result := archiveResult(created, "succeeded")
	result.Archive = strPtr(created.Archive)
	result.ArchiveDigest = strPtr(created.ArchiveDigest)
	result.ByteLength = &created.ByteLength
	result.PayloadMemberCount = &created.MemberCount
	if err := writeArchiveResult(stdout, result); err != nil {
		fmt.Fprintf(stderr, "archive result: %v\n", err)
		return 1
	}
	return 0
}

func archiveResult(created archive.CreateResult, outcome string) ArchiveResult {
	source := created.Source
	if source == "" {
		source, _ = filepath.Abs(".")
	}
	result := ArchiveResult{SchemaVersion: "chorus-review.command-result.v2", Command: "archive", Outcome: outcome, Source: source}
	if created.RunID != "" {
		result.SourceRunID = strPtr(created.RunID)
	}
	return result
}
func strPtr(value string) *string { return &value }

func writeArchiveResult(writer io.Writer, result ArchiveResult) error {
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = writer.Write(append(data, '\n'))
	return err
}

// listenArchive is the file-side dispatch target for the controller-owned
// runListen router. Open verifies all four stages before Listen sees a reader.
func listenArchive(path, format string) ([]byte, []store.Warning, error) {
	file, err := archive.Open(path)
	if err != nil {
		return nil, nil, err
	}
	data, err := runpkg.ListenFromReader(file, file.RunID(), "portable_archive", file.Path(), file.LogLocator(), format)
	return data, nil, err
}
