package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	desktopwin "github.com/reina0721/kanri/desktop-win"
	"github.com/reina0721/kanri/desktop-win/internal/app"
	"github.com/reina0721/kanri/desktop-win/internal/config"
	"github.com/reina0721/kanri/desktop-win/internal/engine"
	"github.com/reina0721/kanri/desktop-win/internal/ipc"
	"github.com/reina0721/kanri/desktop-win/internal/winint"
)

// updatePubKeyBase64 can be injected at build time via -ldflags "-X main.updatePubKeyBase64=..."
var updatePubKeyBase64 string

func main() {
	winint.SetCurrentProcessAppUserModelID()

	var (
		dataDir           = flag.String("data-dir", "", "Kanri desktop state directory")
		startMinimized    = flag.Bool("minimized", false, "Start minimized in the Windows System Tray")
		shellAction       = flag.String("shell-action", "", "Fast-path Explorer context menu action (open-web|copy-share|view-history|sync-now)")
		shellPath         = flag.String("path", "", "Target file or directory path for --shell-action")
		deepLinkURI       = flag.String("uri", "", "Handle a kanri:// deep link URI")
		quitRunning       = flag.Bool("quit", false, "Gracefully quit any running Kanri Desktop instance via Named Pipe IPC")
		postInstall       = flag.Bool("post-install", false, "Register Windows registry, protocol handler, shortcuts, and Explorer hooks after installation")
		preUninstall      = flag.Bool("pre-uninstall", false, "Remove Windows registry, protocol handler, shortcuts, and Explorer hooks before uninstallation")
		repairIntegration = flag.Bool("repair-integration", false, "Repair Windows registry and Explorer integration bindings")
		installDir        = flag.String("install-dir", "", "Installation directory (used with --post-install)")
		installScope      = flag.String("install-scope", "user", "Installation scope: user or machine")
		serverURL         = flag.String("server-url", "", "Pre-configured Kanri server URL written to registry during --post-install")
		noAutoStart       = flag.Bool("no-autostart", false, "Disable Windows login auto-start during --post-install")
		noExplorer        = flag.Bool("no-explorer", false, "Disable Explorer context menu during --post-install")
		noNavPane         = flag.Bool("no-navpane", false, "Disable Explorer Navigation Pane integration during --post-install")
		createDesktop     = flag.Bool("create-desktop", false, "Create a Desktop shortcut during --post-install")
		wipeData          = flag.Bool("wipe-data", false, "Remove local Kanri Desktop metadata/cache during --pre-uninstall")
		printVersion      = flag.Bool("version", false, "Print version and exit")
	)
	flag.Parse()

	if *printVersion {
		fmt.Println(engine.AppVersion)
		return
	}

	// Graceful quit command used by NSIS / WiX installers and self-update before replacing files.
	if *quitRunning {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cli := ipc.NewClient("")
		if cli.Ping(ctx) {
			_ = cli.SendQuit(ctx)
			deadline := time.Now().Add(4 * time.Second)
			for time.Now().Before(deadline) {
				if !cli.Ping(ctx) {
					break
				}
				time.Sleep(150 * time.Millisecond)
			}
		}
		return
	}

	// Installer / Repair lifecycle commands (single source of truth in internal/winint)
	if *postInstall || *repairIntegration {
		exePath, err := os.Executable()
		if err != nil {
			log.Fatalf("resolve executable: %v", err)
		}
		dir := strings.TrimSpace(*installDir)
		if dir == "" {
			dir = filepath.Dir(exePath)
		}
		if err := winint.PostInstall(winint.PostInstallOptions{
			ExePath:            exePath,
			InstallDir:         dir,
			Version:            engine.AppVersion,
			InstallScope:       *installScope,
			Locale:             winint.DetectSystemLocale(),
			ServerURL:          strings.TrimSpace(*serverURL),
			WorkspaceRoot:      winint.DefaultWorkspaceRoot(),
			EnableAutoStart:    !*noAutoStart,
			EnableExplorer:     !*noExplorer,
			EnableNavPane:      !*noNavPane,
			CreateStartMenu:    true,
			CreateDesktopLnk:   *createDesktop,
			WriteUninstallMeta: *postInstall,
		}); err != nil {
			log.Fatalf("post-install registration failed: %v", err)
		}
		return
	}

	if *preUninstall {
		dir := strings.TrimSpace(*dataDir)
		if dir == "" {
			dir = config.DefaultDataDir()
		}
		if err := winint.PreUninstall(winint.PreUninstallOptions{
			WipeUserData: *wipeData,
			DataDir:      dir,
		}); err != nil {
			log.Fatalf("pre-uninstall cleanup failed: %v", err)
		}
		return
	}

	// Support bare positional kanri://... argument from Windows protocol invocation
	targetURI := strings.TrimSpace(*deepLinkURI)
	if targetURI == "" {
		for _, arg := range flag.Args() {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(arg)), winint.URIProtocolScheme+"://") {
				targetURI = strings.TrimSpace(arg)
				break
			}
		}
	}
	if targetURI != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		cli := ipc.NewClient("")
		if cli.Ping(ctx) {
			_ = cli.SendURI(ctx, targetURI)
			cancel()
			return
		}
		cancel()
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
		InitialURI:     targetURI,
		FrontendFS:     desktopwin.FrontendFS(),
	}); err != nil {
		fmt.Fprintf(os.Stderr, "kanri-desktop error: %v\n", err)
		os.Exit(1)
	}
}
