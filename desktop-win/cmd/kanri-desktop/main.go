package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	desktopwin "github.com/reina0721/kanri/desktop-win"
	"github.com/reina0721/kanri/desktop-win/internal/app"
	"github.com/reina0721/kanri/desktop-win/internal/engine"
	"github.com/reina0721/kanri/desktop-win/internal/ipc"
)

// updatePubKeyBase64 can be injected at build time via -ldflags "-X main.updatePubKeyBase64=..."
var updatePubKeyBase64 string

func main() {
	var (
		dataDir        = flag.String("data-dir", "", "Kanri desktop state directory")
		startMinimized = flag.Bool("minimized", false, "Start minimized in the Windows System Tray")
		shellAction    = flag.String("shell-action", "", "Fast-path Explorer context menu action (open-web|copy-share|view-history|sync-now)")
		shellPath      = flag.String("path", "", "Target file or directory path for --shell-action")
		printVersion   = flag.Bool("version", false, "Print version and exit")
	)
	flag.Parse()

	if *printVersion {
		fmt.Println(engine.AppVersion)
		return
	}

	// Fast-path Explorer shell action dispatch: completes in <20ms via Named Pipe without launching WebView2!
	if *shellAction != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		cli := ipc.NewClient("")
		if cli.Ping(ctx) {
			if _, err := cli.SendShellAction(ctx, *shellAction, *shellPath); err != nil {
				log.Fatalf("shell action failed: %v", err)
			}
			return
		}
		// Fallback if tray/service isn't running yet: execute one-shot action directly via Engine.
		eng, err := engine.New(engine.Options{DataDir: *dataDir})
		if err != nil {
			log.Fatalf("init engine for shell action: %v", err)
		}
		defer func() { _ = eng.Stop() }()
		if _, err := eng.HandleShellAction(ctx, *shellAction, *shellPath); err != nil {
			log.Fatalf("shell action failed: %v", err)
		}
		return
	}

	if err := app.Run(app.RunOptions{
		DataDir:        *dataDir,
		StartMinimized: *startMinimized,
		UpdatePubKey:   updatePubKeyBase64,
		FrontendFS:     desktopwin.FrontendFS(),
	}); err != nil {
		fmt.Fprintf(os.Stderr, "kanri-desktop error: %v\n", err)
		os.Exit(1)
	}
}
