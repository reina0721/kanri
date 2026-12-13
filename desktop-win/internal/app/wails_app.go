package app

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/reina0721/kanri/desktop-win/internal/engine"
	"github.com/reina0721/kanri/desktop-win/internal/ipc"
	"github.com/reina0721/kanri/desktop-win/internal/profiles"
	"github.com/reina0721/kanri/desktop-win/internal/updater"
	"github.com/reina0721/kanri/desktop-win/internal/winint"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type RunOptions struct {
	DataDir        string
	StartMinimized bool
	UpdatePubKey   string
	FrontendFS     fs.FS
}

// Run boots the Kanri Windows Desktop Wails v3 application, sync engine, Named Pipe IPC,
// and 4-state Windows System Tray popover.
func Run(opts RunOptions) error {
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

	// Start Named Pipe IPC server for <20ms Explorer context menu dispatch
	ipcSrv := ipc.NewServer(eng, "")
	_ = ipcSrv.Start()

	// Ensure Explorer context menu / autostart honor dynamic Admin Console policy on launch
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
	}

	icons := BuildTrayIcons()
	upd := updater.New(engine.AppVersion, opts.UpdatePubKey)

	var (
		wailsApp *application.App
		mainWin  *application.WebviewWindow
		quitting bool
		quitMu   sync.Mutex
	)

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
		Assets: application.AssetOptions{
			Handler:        combinedHandler,
			DisableLogging: true,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "app.kanri.desktop.win",
			OnSecondInstanceLaunch: func(_ application.SecondInstanceData) {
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

	mainWin = wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:        "kanri-tray-panel",
		Title:       "Kanri Desktop",
		Width:       430,
		Height:      640,
		MinWidth:    380,
		MinHeight:   520,
		AlwaysOnTop: true,
		Hidden:      opts.StartMinimized,
		URL:         "/",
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

	// Configure 4-state Windows System Tray with popover attachment and context menu.
	tray := wailsApp.SystemTray.New()
	tray.SetIcon(icons.ForState(mgr.AggregatedTrayState(rootCtx), 0))
	tray.SetTooltip("Kanri Desktop")
	tray.AttachWindow(mainWin).WindowOffset(8)

	menu := application.NewMenu()
	menu.Add("Open Kanri Panel").OnClick(func(_ *application.Context) {
		tray.ShowWindow()
		mainWin.Focus()
	})
	menu.Add("Sync All Spaces").OnClick(func(_ *application.Context) {
		go func() {
			for _, profileEng := range mgr.AllEngines() {
				spaces, _ := profileEng.DB().ListMountedSpaces(rootCtx)
				for _, sp := range spaces {
					if !sp.Paused {
						_, _ = profileEng.PullSpace(rootCtx, sp.SpaceID)
					}
				}
			}
		}()
	})
	menu.AddSeparator()
	menu.Add("Quit Kanri Desktop").OnClick(func(_ *application.Context) {
		quitMu.Lock()
		quitting = true
		quitMu.Unlock()
		wailsApp.Quit()
	})
	tray.SetMenu(menu)

	// Animate tray icon dynamically when aggregated state == TrayStateSyncing across all profiles.
	var stateMu sync.Mutex
	curState := mgr.AggregatedTrayState(rootCtx)

	mgr.OnEvent(func(_, name string, _ any) {
		if name != "status:updated" {
			return
		}
		agg := mgr.AggregatedTrayState(rootCtx)
		stateMu.Lock()
		curState = agg
		stateMu.Unlock()
		tray.SetIcon(icons.ForState(agg, 0))
		tray.SetTooltip(tooltipForState(agg))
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

	return wailsApp.Run()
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
