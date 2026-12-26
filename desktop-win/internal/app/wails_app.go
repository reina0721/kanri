package app

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/desktop-win/internal/engine"
	"github.com/reina0721/kanri/desktop-win/internal/ipc"
	"github.com/reina0721/kanri/desktop-win/internal/profiles"
	"github.com/reina0721/kanri/desktop-win/internal/state"
	"github.com/reina0721/kanri/desktop-win/internal/updater"
	"github.com/reina0721/kanri/desktop-win/internal/winint"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

type RunOptions struct {
	DataDir        string
	StartMinimized bool
	UpdatePubKey   string
	InitialURI     string
	FrontendFS     fs.FS
}

// Run boots the Kanri Windows Desktop Wails v3 application, sync engine, Named Pipe IPC,
// native Windows Toast notifications, and 4-state Windows System Tray popover.
func Run(opts RunOptions) error {
	winint.SetCurrentProcessAppUserModelID()

	mgr, err := profiles.NewManager(profiles.Options{RootDataDir: opts.DataDir})
	if err != nil {
		return err
	}
	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	if err := mgr.StartAll(rootCtx); err != nil {
		_ = mgr.StopAll()
		return err
	}
	eng := mgr.ActiveEngine()

	// Ensure Explorer context menu / nav pane / autostart honor dynamic Admin Console policy on launch
	if exePath, eErr := os.Executable(); eErr == nil && exePath != "" {
		eff := eng.Config().Effective()
		prefs := eng.Config().Prefs()
		_ = winint.SetAutoStart(prefs.AutoStart, exePath)
		if eff.EffectiveExplorerIntegration {
			loc := prefs.Language
			if loc == "" {
				loc = winint.DetectSystemLocale()
			}
			_ = winint.InstallExplorerContextMenu(exePath, loc)
		}
		if eff.EffectiveNavPaneIntegration {
			if wsRoot := winint.DefaultWorkspaceRoot(); wsRoot != "" {
				_ = os.MkdirAll(wsRoot, 0o755)
				_ = winint.RegisterExplorerNavPane(exePath, wsRoot, "Kanri")
			}
		}
	}

	icons := BuildTrayIcons()
	upd := updater.New(engine.AppVersion, opts.UpdatePubKey)
	notifySvc := notifications.New()

	var (
		wailsApp     *application.App
		workspaceWin *application.WebviewWindow
		mainWin      *application.WebviewWindow
		quitting     bool
		quitMu       sync.Mutex
	)

	requestQuit := func() {
		quitMu.Lock()
		quitting = true
		quitMu.Unlock()
		if wailsApp != nil {
			wailsApp.Quit()
		}
	}

	handleURI := func(rawURI string) {
		trimmed := strings.TrimSpace(rawURI)
		if trimmed == "" {
			return
		}
		if active := mgr.ActiveEngine(); active != nil {
			_ = active.HandleDeepLinkURI(rootCtx, trimmed)
		}
		if workspaceWin != nil {
			workspaceWin.Show()
			workspaceWin.Focus()
			wailsApp.Event.Emit("kanri:deeplink", trimmed)
		} else if mainWin != nil {
			mainWin.Show()
			mainWin.Focus()
		}
	}

	// Start multi-profile Named Pipe IPC server for <20ms Explorer context menu, kanri:// URI, and installer --quit dispatch
	ipcSrv := ipc.NewRouterServer(mgr, handleURI, requestQuit, "")
	_ = ipcSrv.Start()

	sendToast := func(id, title, body string) {
		active := mgr.ActiveEngine()
		if active != nil && !active.Config().Prefs().Notifications {
			return
		}
		if notifySvc == nil {
			return
		}
		_ = notifySvc.SendNotification(notifications.NotificationOptions{
			ID:    id,
			Title: title,
			Body:  body,
		})
	}

	apiHandler := NewMultiProfileAPIHandler(mgr, upd, func() (string, error) {
		if wailsApp == nil {
			return "", nil
		}
		dlg := wailsApp.Dialog.OpenFile().
			SetTitle("Select Kanri Local Sync Folder").
			CanChooseDirectories(true).
			CanChooseFiles(false).
			CanCreateDirectories(true)
		if mainWin != nil {
			dlg.AttachToWindow(mainWin)
		}
		return dlg.PromptForSingleSelection()
	})

	staticHandler := application.AssetFileServerFS(opts.FrontendFS)
	combinedHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/desktop/") {
			apiHandler.ServeHTTP(w, r)
			return
		}
		staticHandler.ServeHTTP(w, r)
	})

	wailsApp = application.New(application.Options{
		Name:        "Kanri Desktop",
		Description: "Kanri Enterprise Knowledge Base Windows Sync Client",
		Icon:        icons.Synced,
		Services: []application.Service{
			application.NewService(notifySvc),
		},
		Assets: application.AssetOptions{
			Handler:        combinedHandler,
			DisableLogging: true,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "app.kanri.desktop.win",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				if uri := extractURIArg(data.Args); uri != "" {
					handleURI(uri)
					return
				}
				if mainWin != nil {
					mainWin.Show()
					mainWin.Focus()
				}
			},
		},
		OnShutdown: func() {
			rootCancel()
			_ = ipcSrv.Close()
			_ = mgr.StopAll()
		},
	})

	apiHandler.SetBroadcastHook(func(snap engine.StatusSnapshot) {
		if wailsApp != nil {
			wailsApp.Event.Emit("status:updated", snap)
		}
	})

	workspaceWin = wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      "kanri-main-workspace",
		Title:     "Kanri",
		Width:     1360,
		Height:    860,
		MinWidth:  960,
		MinHeight: 640,
		Frameless: true,
		Hidden:    opts.StartMinimized,
		URL:       "/?window=workspace",
	})
	workspaceWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		quitMu.Lock()
		isQuitting := quitting
		quitMu.Unlock()
		if !isQuitting {
			e.Cancel()
			workspaceWin.Hide()
		}
	})

	mainWin = wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      "kanri-tray-popover",
		Title:     "Kanri Sync",
		Width:     460,
		Height:    680,
		MinWidth:  400,
		MinHeight: 540,
		Frameless: true,
		Hidden:    true,
		URL:       "/?window=tray",
	})

	updateHWND := func() {
		if mainWin != nil {
			if ptr := mainWin.NativeWindow(); ptr != nil {
				winint.SetHelloParentHWND(uintptr(ptr))
			}
		}
	}
	mainWin.RegisterHook(events.Common.WindowShow, func(_ *application.WindowEvent) {
		updateHWND()
	})
	mainWin.RegisterHook(events.Common.WindowFocus, func(_ *application.WindowEvent) {
		updateHWND()
	})

	// Closing the window hides it to the system tray unless the user explicitly clicked Quit.
	mainWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		quitMu.Lock()
		isQuitting := quitting
		quitMu.Unlock()
		if !isQuitting {
			e.Cancel()
			mainWin.Hide()
		}
	})

	// Configure 4-state Windows System Tray with popover attachment and modern context menu.
	tray := wailsApp.SystemTray.New()
	tray.SetIcon(icons.ForState(mgr.AggregatedTrayState(rootCtx), 0))
	tray.SetTooltip("Kanri Desktop")
	tray.AttachWindow(mainWin).WindowOffset(8)

	menu := application.NewMenu()
	menu.Add("Open Kanri Workspace").OnClick(func(_ *application.Context) {
		if workspaceWin != nil {
			workspaceWin.Show()
			workspaceWin.Focus()
		}
	})
	menu.Add("Open Kanri Sync Tray").OnClick(func(_ *application.Context) {
		tray.ShowWindow()
		mainWin.Focus()
	})
	menu.Add("Open Local Workspace").OnClick(func(_ *application.Context) {
		if wsRoot := winint.DefaultWorkspaceRoot(); wsRoot != "" {
			_ = os.MkdirAll(wsRoot, 0o755)
			_ = winint.OpenFolder(wsRoot)
		}
	})
	menu.Add("Sync All Spaces").OnClick(func(_ *application.Context) {
		go func() {
			for _, profileEng := range mgr.AllEngines() {
				spaces, _ := profileEng.DB().ListMountedSpaces(rootCtx)
				for _, sp := range spaces {
					if !sp.Paused {
						_, _ = profileEng.SyncSpace(rootCtx, sp.SpaceID)
					}
				}
			}
		}()
	})
	menu.Add("Check for Updates").OnClick(func(_ *application.Context) {
		go func() {
			active := mgr.ActiveEngine()
			if active == nil {
				return
			}
			pol := active.Config().Effective()
			res, uErr := upd.CheckWithMode(rootCtx, pol.DesktopUpdateFeedURL, pol.DesktopUpdateChannel, active.OSIntegrationStatus().Installed)
			if uErr == nil && res.Available {
				sendToast("kanri-update", "Kanri Desktop Update Available", fmt.Sprintf("Version %s is ready to install.", res.LatestVersion))
			}
			if mainWin != nil {
				mainWin.Show()
				mainWin.Focus()
			}
		}()
	})
	menu.AddSeparator()
	menu.Add("Quit Kanri Desktop").OnClick(func(_ *application.Context) {
		requestQuit()
	})
	tray.SetMenu(menu)

	// Animate tray icon dynamically when aggregated state == TrayStateSyncing across all profiles,
	// and bridge all status:updated events natively over Wails v3 Event Bus (avoiding Windows AssetServer SSE buffering).
	var stateMu sync.Mutex
	curState := mgr.AggregatedTrayState(rootCtx)

	mgr.OnEvent(func(profileID, name string, payload any) {
		switch name {
		case "status:updated":
			if profileID == mgr.ActiveProfileID() && wailsApp != nil {
				wailsApp.Event.Emit("status:updated", payload)
			}
			agg := mgr.AggregatedTrayState(rootCtx)
			stateMu.Lock()
			curState = agg
			stateMu.Unlock()
			tray.SetIcon(icons.ForState(agg, 0))
			tray.SetTooltip(tooltipForState(agg))

		case "auth:connected":
			if mainWin != nil {
				mainWin.Show()
				mainWin.Focus()
			}
			if acc, ok := payload.(state.Account); ok {
				who := acc.Nickname
				if who == "" {
					who = acc.Email
				}
				sendToast("kanri-auth-ok", "Kanri Desktop Connected", fmt.Sprintf("Signed in as %s", who))
			}

		case "client:revoked":
			sendToast("kanri-revoked", "Device Revoked", "This device was revoked by your administrator.")
			if mainWin != nil {
				mainWin.Show()
				mainWin.Focus()
			}

		case "notification":
			if m, ok := payload.(map[string]any); ok {
				code, _ := m["code"].(string)
				switch code {
				case "sync.attention_required":
					sendToast("kanri-attention", "Sync Attention Required", "Conflicts or permission denials require review in Kanri Desktop.")
				case "space.acl_reconciled":
					sendToast("kanri-acl", "Space Permissions Updated", "Local folder was reconciled after remote permission changes.")
				}
			}
		}
	})

	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		frame := 0
		for {
			select {
			case <-rootCtx.Done():
				return
			case <-ticker.C:
				stateMu.Lock()
				st := curState
				stateMu.Unlock()
				if st == engine.TrayStateSyncing {
					frame = (frame + 1) % 4
					tray.SetIcon(icons.ForState(st, frame))
				}
			}
		}
	}()

	if strings.TrimSpace(opts.InitialURI) != "" {
		go func() {
			time.Sleep(300 * time.Millisecond)
			handleURI(opts.InitialURI)
		}()
	}

	return wailsApp.Run()
}

func extractURIArg(args []string) string {
	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		if strings.HasPrefix(strings.ToLower(arg), winint.URIProtocolScheme+"://") {
			return arg
		}
		if arg == "--uri" || arg == "-uri" {
			if i+1 < len(args) {
				return strings.TrimSpace(args[i+1])
			}
		}
		if strings.HasPrefix(arg, "--uri=") {
			return strings.TrimSpace(strings.TrimPrefix(arg, "--uri="))
		}
	}
	return ""
}

func tooltipForState(st engine.TrayState) string {
	switch st {
	case engine.TrayStateSynced:
		return "Kanri Desktop — Synced"
	case engine.TrayStateSyncing:
		return "Kanri Desktop — Syncing..."
	case engine.TrayStatePending:
		return "Kanri Desktop — Pending Local Changes"
	case engine.TrayStateAttention:
		return "Kanri Desktop — Action Required"
	default:
		return "Kanri Desktop — Signed Out"
	}
}
