package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/catalog"
)

func main() {
	var request bundle.StageRequest
	flag.StringVar(&request.SourceRoot, "source-root", "", "absolute source root")
	flag.StringVar(&request.LayoutPath, "layout", "", "absolute bundle layout")
	flag.StringVar(&request.BinaryPath, "binary", "", "absolute release binary")
	flag.StringVar(&request.OutputRoot, "output", "", "absolute absent output root")
	flag.StringVar(&request.Release.Version, "version", "", "release version")
	flag.StringVar(&request.Release.Commit, "commit", "", "full release commit")
	flag.StringVar(&request.Release.OperatingSystem, "os", runtime.GOOS, "release operating system")
	flag.StringVar(&request.Release.Architecture, "arch", runtime.GOARCH, "release architecture")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "chorus-review-bundle accepts no positional arguments")
		os.Exit(2)
	}
	for _, value := range []*string{&request.SourceRoot, &request.LayoutPath, &request.BinaryPath, &request.OutputRoot} {
		if *value == "" {
			fmt.Fprintln(os.Stderr, "source-root, layout, binary, and output are required")
			os.Exit(2)
		}
		absolute, err := filepath.Abs(*value)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		*value = filepath.Clean(absolute)
	}
	if request.Release.Version == "" || request.Release.Commit == "" {
		fmt.Fprintln(os.Stderr, "version and commit are required")
		os.Exit(2)
	}
	if _, err := catalog.ActiveResponseSchemaInventory(); err != nil {
		fmt.Fprintf(os.Stderr, "active response-schema preparation: %v\n", err)
		os.Exit(1)
	}
	result, err := bundle.Stage(request)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bundle stage: %v\n", err)
		os.Exit(1)
	}
	if err = json.NewEncoder(os.Stdout).Encode(result); err != nil {
		fmt.Fprintf(os.Stderr, "bundle result: %v\n", err)
		os.Exit(1)
	}
}
