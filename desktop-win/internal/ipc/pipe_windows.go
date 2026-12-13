//go:build windows

package ipc

import (
	"context"
	"fmt"
	"net"
	"os/user"
	"time"

	"github.com/Microsoft/go-winio"
)

// DefaultPipePath returns a per-user Windows Named Pipe path so concurrent interactive sessions stay isolated.
func DefaultPipePath() string {
	u, err := user.Current()
	if err != nil || u.Uid == "" {
		return `\\.\pipe\kanri-desktop-ipc`
	}
	return fmt.Sprintf(`\\.\pipe\kanri-desktop-ipc-%s`, u.Uid)
}

func listenPipe(pipePath string) (net.Listener, error) {
	cfg := &winio.PipeConfig{
		InputBufferSize:  65536,
		OutputBufferSize: 65536,
	}
	// Restrict Named Pipe access to LocalSystem + current logged-in user SID (zero world-writable exposure).
	if u, err := user.Current(); err == nil && u.Uid != "" {
		cfg.SecurityDescriptor = fmt.Sprintf("D:P(A;;GA;;;SY)(A;;GA;;;%s)", u.Uid)
	}
	return winio.ListenPipe(pipePath, cfg)
}

func dialPipe(ctx context.Context, pipePath string) (net.Conn, error) {
	d := 3 * time.Second
	if dl, ok := ctx.Deadline(); ok {
		if rem := time.Until(dl); rem > 0 && rem < d {
			d = rem
		}
	}
	return winio.DialPipe(pipePath, &d)
}
