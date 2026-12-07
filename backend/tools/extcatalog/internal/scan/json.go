// Package scan reads declarations and Go signatures without executing extension code.
package scan

import "github.com/reina0721/kanri/backend/tools/extcatalog/manifestfile"

type ExtensionFile = manifestfile.ExtensionFile

// ReadJSON uses the same version-aware on-disk format as external fixture consumers.
func ReadJSON(path string, dest any) error { return manifestfile.Read(path, dest) }
