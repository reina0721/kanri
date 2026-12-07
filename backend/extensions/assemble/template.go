package assemble

import (
	"embed"
	"io/fs"
)

//go:embed plan.go bind.go start.go
var adapterSource embed.FS

// Template returns the version-matched local adapter implementation for an
// external product using only the public kernel and contracts modules.
func Template() fs.FS { return adapterSource }
