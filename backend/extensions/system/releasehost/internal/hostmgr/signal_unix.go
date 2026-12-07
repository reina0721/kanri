//go:build !windows

package hostmgr

import (
	"os"
	"syscall"
)

func sendGracefulStop(p *os.Process) error {
	if p == nil {
		return nil
	}
	return p.Signal(syscall.SIGTERM)
}
