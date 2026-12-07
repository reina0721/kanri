// Command system-updater runs the systemupdater host generation supervisor delivery.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/reina0721/kanri/backend/extensions/catalog/systemupdater"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if systemupdater.Run(ctx, os.Stderr) != nil {
		os.Exit(1)
	}
}
