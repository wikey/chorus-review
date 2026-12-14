package main

import (
	"chorus-review-spike/internal/decision"
	"flag"
	"fmt"
	"os"
)

func run(args []string) error {
	if len(args) == 0 || args[0] != "decision" {
		return fmt.Errorf("usage: chorus-review-spike decision --input PATH --json-out PATH --markdown-out PATH")
	}
	f := flag.NewFlagSet("decision", flag.ContinueOnError)
	f.SetOutput(os.Stderr)
	in := f.String("input", "", "input evidence")
	jsonOut := f.String("json-out", "", "JSON report")
	markdownOut := f.String("markdown-out", "", "Markdown report")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if f.NArg() != 0 || *in == "" || *jsonOut == "" || *markdownOut == "" {
		return fmt.Errorf("input and both output paths are required")
	}
	_, err := decision.WriteReports(*in, *jsonOut, *markdownOut)
	return err
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}
