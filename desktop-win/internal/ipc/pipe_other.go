//go:build !windows

package ipc

import (
	"context"
	"net"
	"os"
	"path/filepath"
)

func DefaultPipePath() string {
	return filepath.Join(os.TempDir(), "kanri-desktop-ipc.sock")
}

func listenPipe(pipePath string) (net.Listener, error) {
	_ = os.Remove(pipePath)
	return net.Listen("unix", pipePath)
}

func dialPipe(ctx context.Context, pipePath string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", pipePath)
}
