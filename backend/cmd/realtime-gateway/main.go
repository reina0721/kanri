// Command realtime-gateway runs the realtimegateway delivery.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/reina0721/kanri/backend/extensions/catalog/realtimegateway"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if realtimegateway.Run(ctx, os.Stderr) != nil {
		os.Exit(1)
	}
}
