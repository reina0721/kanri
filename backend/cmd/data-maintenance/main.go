// Command data-maintenance inspects or repairs data using the independent maintenance release.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/reina0721/kanri/backend/extensions/catalog/datamaintain"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if datamaintain.Run(ctx, os.Stderr) != nil {
		os.Exit(1)
	}
}
