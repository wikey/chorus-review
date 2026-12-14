package run_test

import (
	"context"
	"io"
	"testing"

	"github.com/wikey/chorus-review/internal/cli"
	"github.com/wikey/chorus-review/internal/run"
)

func TestServiceGraphReachesShippedHandlersWithExistingOperations(t *testing.T) {
	run.RunCoreServiceHandlerCases(t, func(ctx context.Context, args []string, out, diagnostic io.Writer, service run.Service, executable string) int {
		return (cli.Handler{Service: service, ExecutablePath: func() (string, error) { return executable, nil }}).Run(ctx, args, out, diagnostic)
	})
}
