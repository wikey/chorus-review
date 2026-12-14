package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/wikey/chorus-review/internal/configassets"
)

func main() {
	root := flag.String("root", ".", "repository root")
	check := flag.Bool("check", false, "validate canonical semantics and generated trees without writing")
	flag.Parse()
	if flag.NArg() != 0 || !*check {
		fail("usage: chorus-review-config-assets --check [--root PATH]")
	}
	_, err := configassets.CheckProductTree(*root)
	if err != nil {
		fail(err.Error())
	}
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(2)
}
