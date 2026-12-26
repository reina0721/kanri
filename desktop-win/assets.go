package desktopwin

import (
	"embed"
	"io/fs"
)

//go:embed all:internal/webui/dist
var rawFrontendFS embed.FS

// FrontendFS returns the built @kanri/desktop-win dual-window SPA rooted at internal/webui/dist.
func FrontendFS() fs.FS {
	sub, err := fs.Sub(rawFrontendFS, "internal/webui/dist")
	if err != nil {
		return rawFrontendFS
	}
	return sub
}
