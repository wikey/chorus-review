package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/wikey/chorus-review/internal/doccheck"
)

func main() {
	root := flag.String("root", ".", "repository root")
	manifest := flag.String("manifest", "config/documentation-surfaces.yaml", "documentation surface manifest")
	flag.Parse()

	result, err := doccheck.Check(*root, *manifest)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("documentation checks passed: pages=%d lines=%d\n", result.CheckedPages, result.TotalLines)
}
