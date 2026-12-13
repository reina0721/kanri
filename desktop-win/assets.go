package desktopwin

import (
	"embed"
	"io/fs"
)

//go:embed all:frontend/dist
var rawFrontendFS embed.FS

// FrontendFS returns the built React 19 UI rooted at frontend/dist.
func FrontendFS() fs.FS {
	sub, err := fs.Sub(rawFrontendFS, "frontend/dist")
	if err != nil {
		return rawFrontendFS
	}
	return sub
}
