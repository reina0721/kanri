package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/reina0721/kanri/backend/extensions/catalog/serverfull"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serverfull.RunWithDiagnostics(ctx, os.Stderr); err != nil {
		os.Exit(1)
	}
}
