//go:build windows

package main

import (
	"context"
	"log"

	"github.com/reina0721/kanri/desktop-win/internal/winint"
	"golang.org/x/sys/windows/svc"
)

type kanriServiceHandler struct {
	dataDir  string
	pipePath string
}

func (h *kanriServiceHandler) Execute(_ []string, r <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	status <- svc.Status{State: svc.StartPending}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runDaemon(ctx, h.dataDir, h.pipePath)
	}()

	status <- svc.Status{State: svc.Running, Accepts: accepted}

	for {
		select {
		case err := <-done:
			if err != nil {
				log.Printf("kanri-syncd daemon error: %v", err)
				status <- svc.Status{State: svc.Stopped}
				return false, 1
			}
			status <- svc.Status{State: svc.Stopped}
			return false, 0
		case req := <-r:
			switch req.Cmd {
			case svc.Interrogate:
				status <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				<-done
				status <- svc.Status{State: svc.Stopped}
				return false, 0
			}
		}
	}
}

func runWindowsService(dataDir, pipePath string) error {
	return svc.Run(winint.WindowsServiceName, &kanriServiceHandler{
		dataDir:  dataDir,
		pipePath: pipePath,
	})
}
