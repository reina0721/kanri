//go:build windows

package hostmgr

import "os"

func sendGracefulStop(p *os.Process) error {
	if p == nil {
		return nil
	}
	if err := p.Signal(os.Interrupt); err == nil {
		return nil
	}
	return p.Kill()
}
