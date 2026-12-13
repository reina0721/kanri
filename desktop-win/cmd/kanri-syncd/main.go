package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/reina0721/kanri/desktop-win/internal/engine"
	"github.com/reina0721/kanri/desktop-win/internal/ipc"
	"github.com/reina0721/kanri/desktop-win/internal/winint"
)

func main() {
	var (
		dataDir   = flag.String("data-dir", "", "Kanri desktop state directory (default %LOCALAPPDATA%\\KanriDesktop)")
		pipePath  = flag.String("pipe", "", "Named Pipe IPC address")
		asService = flag.Bool("service", false, "Run under Windows Service Control Manager")
		doInstall = flag.Bool("install", false, "Install KanriSyncDaemon Windows Service")
		doRemove  = flag.Bool("uninstall", false, "Uninstall KanriSyncDaemon Windows Service")
		doStart   = flag.Bool("start", false, "Start KanriSyncDaemon Windows Service")
		doStop    = flag.Bool("stop", false, "Stop KanriSyncDaemon Windows Service")
		doStatus  = flag.Bool("status", false, "Print KanriSyncDaemon Windows Service status")
	)
	flag.Parse()

	exePath, _ := os.Executable()
	switch {
	case *doInstall:
		if err := winint.InstallService(exePath, *dataDir); err != nil {
			log.Fatalf("install service failed: %v", err)
		}
		fmt.Println("KanriSyncDaemon installed.")
		return
	case *doRemove:
		if err := winint.UninstallService(); err != nil {
			log.Fatalf("uninstall service failed: %v", err)
		}
		fmt.Println("KanriSyncDaemon uninstalled.")
		return
	case *doStart:
		if err := winint.StartService(); err != nil {
			log.Fatalf("start service failed: %v", err)
		}
		fmt.Println("KanriSyncDaemon started.")
		return
	case *doStop:
		if err := winint.StopService(); err != nil {
			log.Fatalf("stop service failed: %v", err)
		}
		fmt.Println("KanriSyncDaemon stopped.")
		return
	case *doStatus:
		st := winint.QueryServiceStatus()
		fmt.Printf("supported=%v installed=%v running=%v state=%s\n", st.Supported, st.Installed, st.Running, st.State)
		return
	}

	if *asService || winint.IsRunningAsService() {
		if err := runWindowsService(*dataDir, *pipePath); err != nil {
			log.Fatalf("service exited with error: %v", err)
		}
		return
	}

	if err := runForeground(*dataDir, *pipePath); err != nil {
		log.Fatalf("kanri-syncd exited with error: %v", err)
	}
}

func runForeground(dataDir, pipePath string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runDaemon(ctx, dataDir, pipePath)
}

func runDaemon(ctx context.Context, dataDir, pipePath string) error {
	eng, err := engine.New(engine.Options{DataDir: dataDir})
	if err != nil {
		return err
	}
	if err := eng.Start(ctx); err != nil {
		_ = eng.Stop()
		return err
	}
	srv := ipc.NewServer(eng, pipePath)
	if err := srv.Start(); err != nil {
		_ = eng.Stop()
		return err
	}
	log.Printf("kanri-syncd listening on %s (version %s)", srv.PipePath(), engine.AppVersion)
	<-ctx.Done()
	log.Printf("kanri-syncd shutting down quiescently...")
	_ = srv.Close()
	return eng.Stop()
}
