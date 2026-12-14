package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/wikey/chorus-review/internal/cli"
	"github.com/wikey/chorus-review/internal/inference"
)

func main() {
	if handled, code := inference.RunAttemptOwnerPrivateMode(os.Args[1:]); handled {
		os.Exit(code)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}
